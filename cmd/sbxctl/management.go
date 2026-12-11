package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	sbx "github.com/docker/sandbox-sdk/go"
)

type sdkCommand func(context.Context, *sbx.Client) (int, error)

func managementAction(timeout time.Duration, action func(context.Context, *sbx.Client) error) sdkCommand {
	return func(ctx context.Context, sdk *sbx.Client) (int, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		err := action(ctx, sdk)
		return codeFor(err), err
	}
}

func (a application) managementCommand(args []string) (sdkCommand, error) {
	switch args[0] {
	case "create":
		return a.createCommand(args[1:])
	case "inspect", "start", "stop", "rm", "ttl":
		return a.sandboxCommand(args)
	case "exec":
		return a.execCommand(args[1:])
	case "attach":
		return a.attachCommand(args[1:])
	case "process", "signal":
		return a.processCommand(args)
	case "port":
		return a.portCommand(args[1:])
	case "volume":
		return a.volumeCommand(args[1:])
	case "kit":
		return a.kitCommand(args[1:])
	case "secret":
		return a.secretCommand(args[1:])
	default:
		return nil, fmt.Errorf("unknown command %q; run sbxctl --help", args[0])
	}
}

func (a application) printJSON(value any) error {
	return json.NewEncoder(a.stdout).Encode(value)
}

func findSandbox(ctx context.Context, sdk *sbx.Client, name string) (*sbx.Sandbox, error) {
	sandbox, err := sdk.Sandboxes.Get(ctx, name)
	if errors.Is(err, sbx.ErrNotFound) {
		return sdk.Sandboxes.GetByDisplayName(ctx, name)
	}
	return sandbox, err
}

func (a application) createCommand(args []string) (sdkCommand, error) {
	const usage = "usage: sbxctl create NAME [--kit REF] [--volume PATH=ID] [--credential SERVICE=ID]"
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return nil, errors.New(usage)
	}
	f := flags("create")
	var options []sbx.CreateOption
	options = append(options, sbx.WithDisplayName(args[0]), sbx.WithoutAutomaticBinding())
	f.Func("kit", "", func(ref string) error {
		if ref == "" {
			return errors.New("kit reference cannot be empty")
		}
		options = append(options, sbx.WithKit(ref))
		return nil
	})
	f.Func("volume", "", func(value string) error {
		path, id, ok := strings.Cut(value, "=")
		if !ok || !strings.HasPrefix(path, "/") || id == "" {
			return errors.New("volume requires an absolute sandbox PATH=ID")
		}
		options = append(options, sbx.WithVolume(path, id))
		return nil
	})
	f.Func("credential", "", func(value string) error {
		service, id, ok := strings.Cut(value, "=")
		if !ok || service == "" || id == "" {
			return errors.New("credential requires SERVICE=ID")
		}
		options = append(options, sbx.WithCredential(service, id))
		return nil
	})
	if err := f.Parse(args[1:]); err != nil {
		return nil, err
	}
	if f.NArg() != 0 {
		return nil, errors.New(usage)
	}
	return managementAction(3*time.Minute, func(ctx context.Context, sdk *sbx.Client) error {
		sandbox, err := sdk.Sandboxes.Create(ctx, options...)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(a.stdout, sandbox.ID())
		return err
	}), nil
}

func (a application) sandboxCommand(args []string) (sdkCommand, error) {
	verb := args[0]
	var timeout time.Duration
	if verb == "ttl" {
		if len(args) != 3 {
			return nil, errors.New("usage: sbxctl ttl SANDBOX DURATION")
		}
		var err error
		timeout, err = time.ParseDuration(args[2])
		if err != nil || timeout <= 0 {
			return nil, errors.New("ttl requires a positive duration such as 30m")
		}
	} else if len(args) != 2 {
		return nil, fmt.Errorf("usage: sbxctl %s SANDBOX", verb)
	}
	return managementAction(3*time.Minute, func(ctx context.Context, sdk *sbx.Client) error {
		sandbox, err := findSandbox(ctx, sdk, args[1])
		if err != nil {
			return err
		}
		switch verb {
		case "inspect":
			return a.printJSON(sandbox.Info())
		case "start":
			return sandbox.Start(ctx)
		case "stop":
			return sandbox.Stop(ctx)
		case "rm":
			return sandbox.Delete(ctx)
		case "ttl":
			return sandbox.RenewTimeout(ctx, timeout)
		default:
			panic("unhandled sandbox command")
		}
	}), nil
}
