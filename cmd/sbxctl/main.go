package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/Makepad-fr/sbxctl"
	sbx "github.com/docker/sandbox-sdk/go"
)

const help = `Usage:
  sbxctl context create NAME [--ssh HOST] [--socket PATH] [--ssh-config FILE]
  sbxctl context ls [--json]
  sbxctl context use NAME
  sbxctl [--context NAME] ls [--json]
  sbxctl [--context NAME] create NAME [--kit REF] [--volume PATH=ID] [--credential SERVICE=ID]
  sbxctl [--context NAME] inspect|start|stop|rm SANDBOX
  sbxctl [--context NAME] ttl SANDBOX DURATION
  sbxctl [--context NAME] exec SANDBOX [--tty] [--detach] [--timeout DURATION] -- COMMAND [ARG ...]
  sbxctl [--context NAME] attach SANDBOX PROCESS [--tty] [--timeout DURATION]
  sbxctl [--context NAME] process ls SANDBOX
  sbxctl [--context NAME] signal SANDBOX PROCESS SIGNAL
  sbxctl [--context NAME] port ls SANDBOX
  sbxctl [--context NAME] port publish|inspect|rm SANDBOX PORT
  sbxctl [--context NAME] volume ls
  sbxctl [--context NAME] volume create NAME
  sbxctl [--context NAME] volume inspect|rm ID
  sbxctl [--context NAME] volume rename ID NAME
  sbxctl [--context NAME] kit resolve REF [REF ...]
  sbxctl [--context NAME] secret ls
  sbxctl [--context NAME] secret create NAME --service SERVICE
  sbxctl [--context NAME] secret create NAME --host DOMAIN --header HEADER [--format FORMAT]
  sbxctl [--context NAME] secret inspect|domains ID
  sbxctl [--context NAME] secret approve ID DOMAIN [DOMAIN ...]
  sbxctl [--context NAME] run [--kit REF] [--timeout SECONDS] -- COMMAND [ARG ...]

SSH contexts discover the socket unless --socket is set. Local contexts require --socket.
Context selection: --context, SANDBOX_CONTEXT, then context use.
Run streams output from a disposable sandbox and returns the guest exit code.
`

func main() {
	os.Exit(entry())
}

func entry() int {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		select {
		case sig := <-signals:
			cancel(interrupted{sig})
		case <-ctx.Done():
		}
	}()
	home := os.Getenv("XDG_CONFIG_HOME")
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		home = filepath.Join(home, ".config")
	}
	app := application{
		store:      contextStore(filepath.Join(home, "sandbox-context")),
		envContext: os.Getenv("SANDBOX_CONTEXT"),
		stdin:      os.Stdin, stdout: os.Stdout, stderr: os.Stderr, newClient: newClient,
	}
	code, err := app.run(ctx, os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	var stopped interrupted
	if errors.As(context.Cause(ctx), &stopped) {
		return 128 + int(stopped.Signal.(syscall.Signal))
	}
	return code
}

type interrupted struct{ os.Signal }

func (i interrupted) Error() string { return "interrupted by " + i.String() }

type application struct {
	store          contextStore
	envContext     string
	stdin          io.Reader
	stdout, stderr io.Writer
	newClient      func(sbxctl.Endpoint) (sandboxClient, error)
}

type sandboxClient interface {
	List(context.Context) ([]sbxctl.Sandbox, error)
	Run(context.Context, []string, sbxctl.RunOptions) (int, error)
	WithSDK(context.Context, func(*sbx.Client) error) error
}

func newClient(endpoint sbxctl.Endpoint) (sandboxClient, error) {
	return sbxctl.NewClient(endpoint)
}

func flags(name string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	return f
}

func (a application) run(ctx context.Context, args []string) (int, error) {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		_, err := fmt.Fprint(a.stdout, help)
		return codeFor(err), err
	}
	if args[0] == "context" {
		err := a.contextCommand(ctx, args[1:])
		return codeFor(err), err
	}
	explicit := ""
	if args[0] == "--context" {
		if len(args) < 3 || args[1] == "" {
			return 1, errors.New("--context requires a name and a command")
		}
		explicit, args = args[1], args[2:]
	}
	var management sdkCommand
	var listJSON bool
	var kit string
	var timeout time.Duration
	var command []string
	switch args[0] {
	case "ls":
		f := flags("ls")
		f.BoolVar(&listJSON, "json", false, "")
		if err := f.Parse(args[1:]); err != nil {
			return 1, err
		}
		if f.NArg() != 0 {
			return 1, errors.New("usage: sbxctl ls [--json]")
		}
	case "run":
		f := flags("run")
		f.StringVar(&kit, "kit", "", "")
		seconds := f.String("timeout", "60", "")
		separator := 1
		for separator < len(args) && args[separator] != "--" {
			separator++
		}
		if separator >= len(args)-1 {
			return 1, errors.New("usage: sbxctl run [--kit REF] [--timeout SECONDS] -- COMMAND [ARG ...]")
		}
		if err := f.Parse(args[1:separator]); err != nil {
			return 1, err
		}
		if f.NArg() != 0 {
			return 1, errors.New("place the command after --")
		}
		n, err := strconv.ParseInt(*seconds, 10, 64)
		if err != nil || n <= 0 || n > int64((1<<63-1)/time.Second) {
			return 1, errors.New("--timeout requires a positive whole number of seconds")
		}
		timeout, command = time.Duration(n)*time.Second, args[separator+1:]
	default:
		var err error
		management, err = a.managementCommand(args)
		if err != nil {
			return 1, err
		}
	}
	name, err := selectedContext(a.store, explicit, a.envContext)
	if err != nil {
		return 1, err
	}
	config, err := a.store.read(name)
	if err != nil {
		return 1, err
	}
	client, err := a.newClient(config)
	if err != nil {
		return 1, fmt.Errorf("context %q: %w", name, err)
	}
	var code int
	if management != nil {
		err = client.WithSDK(ctx, func(sdk *sbx.Client) error {
			var runErr error
			code, runErr = management(ctx, sdk)
			return runErr
		})
	} else {
		code, err = a.execute(ctx, client, command, sbxctl.RunOptions{
			Kit: kit, Timeout: timeout, Stdout: a.stdout, Stderr: a.stderr,
		}, listJSON)
	}
	if err != nil {
		return 1, fmt.Errorf("context %q: %w", name, err)
	}
	return code, nil
}

func (a application) execute(ctx context.Context, client sandboxClient, command []string, options sbxctl.RunOptions, listJSON bool) (int, error) {
	if command != nil {
		return client.Run(ctx, command, options)
	}
	listCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	entries, err := client.List(listCtx)
	if err != nil {
		return 1, err
	}
	if listJSON {
		err := json.NewEncoder(a.stdout).Encode(entries)
		return codeFor(err), err
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tID\tSTATUS")
	for _, item := range entries {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", item.Name, item.ID, item.Status)
	}
	err = tw.Flush()
	return codeFor(err), err
}

func codeFor(err error) int {
	if err != nil {
		return 1
	}
	return 0
}

func (a application) contextCommand(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: sbxctl context create|ls|use")
	}
	switch args[0] {
	case "create":
		if len(args) < 2 {
			return errors.New("usage: sbxctl context create NAME [--ssh HOST] [--socket PATH] [--ssh-config FILE]")
		}
		f := flags("context create")
		config := sbxctl.Endpoint{}
		f.StringVar(&config.Socket, "socket", "", "")
		f.StringVar(&config.Host, "ssh", "", "")
		f.StringVar(&config.SSHConfig, "ssh-config", "", "")
		if err := f.Parse(args[2:]); err != nil {
			return err
		}
		if f.NArg() != 0 {
			return errors.New("unexpected context create arguments")
		}
		if _, err := a.store.path(args[1]); err != nil {
			return err
		}
		config, err := config.ResolveSocket(ctx)
		if err != nil {
			return err
		}
		if err := a.store.create(args[1], config); err != nil {
			return err
		}
		_, err = fmt.Fprintln(a.stdout, args[1])
		return err
	case "use":
		if len(args) != 2 {
			return errors.New("usage: sbxctl context use NAME")
		}
		if err := a.store.use(args[1]); err != nil {
			return err
		}
		_, err := fmt.Fprintln(a.stdout, args[1])
		return err
	case "ls":
		f := flags("context ls")
		asJSON := f.Bool("json", false, "")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 0 {
			return errors.New("usage: sbxctl context ls [--json]")
		}
		entries, err := a.store.list()
		if err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(a.stdout).Encode(entries)
		}
		tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tTYPE\tENDPOINT")
		for _, entry := range entries {
			name := entry.Name
			if entry.Active {
				name += " *"
			}
			kind, target := "local", entry.Socket
			if entry.Host != "" {
				kind, target = "ssh", entry.Host+":"+entry.Socket
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", name, kind, target)
		}
		return tw.Flush()
	default:
		return fmt.Errorf("unknown context command %q", args[0])
	}
}
