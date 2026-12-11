package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	sbx "github.com/docker/sandbox-sdk/go"
)

func (a application) execCommand(args []string) (sdkCommand, error) {
	const usage = "usage: sbxctl exec SANDBOX [--tty] [--detach] [--timeout DURATION] -- COMMAND [ARG ...]"
	separator := slices.Index(args, "--")
	if separator < 1 || separator >= len(args)-1 || args[separator+1] == "" {
		return nil, errors.New(usage)
	}
	f := flags("exec")
	tty := f.Bool("tty", false, "")
	detach := f.Bool("detach", false, "")
	timeout := f.Duration("timeout", 0, "")
	if err := f.Parse(args[1:separator]); err != nil {
		return nil, err
	}
	if f.NArg() != 0 || *timeout < 0 {
		return nil, errors.New(usage)
	}
	command := args[separator+1:]
	return func(ctx context.Context, sdk *sbx.Client) (int, error) {
		if *timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, *timeout)
			defer cancel()
		}
		sandbox, err := findSandbox(ctx, sdk, args[0])
		if err != nil {
			return 1, err
		}
		cmd := sandbox.Command(command[0], command[1:]...)
		if *detach {
			var opts []sbx.StartOption
			if *tty {
				opts = append(opts, sbx.WithPTY(sbx.CurrentConsole().Size()))
			}
			process, err := cmd.Start(ctx, opts...)
			if err != nil {
				return 1, err
			}
			_, err = fmt.Fprintln(a.stdout, process.ID())
			return codeFor(err), err
		}
		if *tty {
			cmd.Console = sbx.CurrentConsole()
		} else {
			cmd.Stdout, cmd.Stderr = a.stdout, a.stderr
		}
		err = cmd.Run(ctx)
		var exit *sbx.ExitError
		if errors.As(err, &exit) && exit.ExitCode >= 0 && exit.ExitCode <= 255 {
			return exit.ExitCode, nil
		}
		return codeFor(err), err
	}, nil
}

func (a application) attachCommand(args []string) (sdkCommand, error) {
	const usage = "usage: sbxctl attach SANDBOX PROCESS [--tty] [--timeout DURATION]"
	if len(args) < 2 {
		return nil, errors.New(usage)
	}
	f := flags("attach")
	tty := f.Bool("tty", false, "")
	timeout := f.Duration("timeout", 0, "")
	if err := f.Parse(args[2:]); err != nil {
		return nil, err
	}
	if f.NArg() != 0 || *timeout < 0 {
		return nil, errors.New(usage)
	}
	return func(ctx context.Context, sdk *sbx.Client) (int, error) {
		if *timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, *timeout)
			defer cancel()
		}
		sandbox, err := findSandbox(ctx, sdk, args[0])
		if err != nil {
			return 1, err
		}
		process, err := sandbox.GetProcess(ctx, args[1])
		if err != nil {
			return 1, err
		}
		var exit sbx.ProcessExit
		if *tty {
			exit, err = process.AttachConsole(ctx, sbx.CurrentConsole())
		} else {
			exit, err = a.attachOutput(ctx, process)
		}
		if err != nil {
			return 1, err
		}
		if exit.ExitCode < 0 || exit.ExitCode > 255 {
			return 1, fmt.Errorf("invalid guest exit status %d", exit.ExitCode)
		}
		return exit.ExitCode, nil
	}, nil
}

func (a application) attachOutput(ctx context.Context, process *sbx.Process) (sbx.ProcessExit, error) {
	attachment, err := process.Attach(ctx)
	if err != nil {
		return sbx.ProcessExit{}, err
	}
	defer attachment.Close()
	for chunk, err := range attachment.OutputChunked() {
		if err != nil {
			return sbx.ProcessExit{}, err
		}
		writer := a.stdout
		if chunk.Stream == sbx.OutputStreamStderr {
			writer = a.stderr
		}
		if _, err := writer.Write(chunk.Data); err != nil {
			return sbx.ProcessExit{}, err
		}
	}
	return attachment.Wait()
}

func (a application) processCommand(args []string) (sdkCommand, error) {
	if args[0] == "process" {
		if len(args) != 3 || args[1] != "ls" {
			return nil, errors.New("usage: sbxctl process ls SANDBOX")
		}
		return managementAction(15*time.Second, func(ctx context.Context, sdk *sbx.Client) error {
			sandbox, err := findSandbox(ctx, sdk, args[2])
			if err != nil {
				return err
			}
			items := []sbx.ProcessInfo{}
			for process, err := range sandbox.ListProcesses(ctx, sbx.ProcessListOptions{}) {
				if err != nil {
					return err
				}
				items = append(items, process.Info())
			}
			return a.printJSON(items)
		}), nil
	}
	if len(args) != 4 {
		return nil, errors.New("usage: sbxctl signal SANDBOX PROCESS SIGNAL")
	}
	signal := sbx.Signal(strings.TrimPrefix(strings.ToLower(args[3]), "sig"))
	switch signal {
	case sbx.SignalTerm, sbx.SignalKill, sbx.SignalInt, sbx.SignalHup, sbx.SignalQuit, sbx.SignalUsr1, sbx.SignalUsr2:
	default:
		return nil, fmt.Errorf("unsupported signal %q", args[3])
	}
	return managementAction(15*time.Second, func(ctx context.Context, sdk *sbx.Client) error {
		sandbox, err := findSandbox(ctx, sdk, args[1])
		if err != nil {
			return err
		}
		process, err := sandbox.GetProcess(ctx, args[2])
		if err != nil {
			return err
		}
		return process.Signal(ctx, signal)
	}), nil
}
