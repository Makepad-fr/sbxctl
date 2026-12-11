package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	sbx "github.com/docker/sandbox-sdk/go"
	"golang.org/x/term"
)

func (a application) kitCommand(args []string) (sdkCommand, error) {
	const usage = "usage: sbxctl kit resolve REF [REF ...]"
	if len(args) < 2 || args[0] != "resolve" {
		return nil, errors.New(usage)
	}
	spec := make([]sbx.SpecOption, 0, len(args)-1)
	for _, ref := range args[1:] {
		if ref == "" || strings.HasPrefix(ref, "-") {
			return nil, errors.New(usage)
		}
		spec = append(spec, sbx.WithKit(ref))
	}
	return managementAction(time.Minute, func(ctx context.Context, sdk *sbx.Client) error {
		composition, err := sdk.Kits.Resolve(ctx, sbx.NewSpec(spec...))
		if err != nil {
			return err
		}
		return a.printJSON(composition)
	}), nil
}

func (a application) secretCommand(args []string) (sdkCommand, error) {
	const usage = "usage: sbxctl secret ls | create NAME ... | inspect ID | domains ID | approve ID DOMAIN [DOMAIN ...]"
	if len(args) == 0 {
		return nil, errors.New(usage)
	}
	switch args[0] {
	case "create":
		return a.createSecretCommand(args[1:])
	case "ls":
		if len(args) != 1 {
			return nil, errors.New(usage)
		}
	case "inspect", "domains":
		if len(args) != 2 || args[1] == "" {
			return nil, errors.New(usage)
		}
	case "approve":
		if len(args) < 3 || args[1] == "" {
			return nil, errors.New(usage)
		}
	default:
		return nil, errors.New(usage)
	}

	return managementAction(30*time.Second, func(ctx context.Context, sdk *sbx.Client) error {
		switch args[0] {
		case "ls":
			items := []sbx.SecretInfo{}
			for secret, err := range sdk.Secrets.List(ctx, sbx.SecretListOptions{}) {
				if err != nil {
					return err
				}
				items = append(items, secret.Info())
			}
			return a.printJSON(items)
		case "inspect":
			secret, err := sdk.Secrets.Get(ctx, args[1])
			if err != nil {
				return err
			}
			return a.printJSON(secret.Info())
		case "domains":
			domains, err := sdk.Secrets.ApprovedDomains(ctx, args[1])
			if err != nil {
				return err
			}
			return a.printJSON(domains)
		default:
			domains, err := sdk.Secrets.ApproveDomains(ctx, args[1], args[2:]...)
			if err != nil {
				return err
			}
			return a.printJSON(domains)
		}
	}), nil
}

func (a application) createSecretCommand(args []string) (sdkCommand, error) {
	const usage = "usage: sbxctl secret create NAME --service SERVICE | sbxctl secret create NAME --host DOMAIN --header HEADER [--format FORMAT] (value from stdin)"
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return nil, errors.New(usage)
	}
	f := flags("secret create")
	service := f.String("service", "", "")
	var injection sbx.SecretInjection
	f.StringVar(&injection.Header, "header", "", "")
	f.StringVar(&injection.Format, "format", "", "")
	f.Func("host", "", func(host string) error {
		if host == "" {
			return errors.New("secret host cannot be empty")
		}
		injection.Hosts = append(injection.Hosts, host)
		return nil
	})
	if err := f.Parse(args[1:]); err != nil {
		return nil, err
	}
	token := *service != ""
	customOptions := injection.Header != "" || injection.Format != "" || len(injection.Hosts) != 0
	if f.NArg() != 0 || token && customOptions || !token && (injection.Header == "" || len(injection.Hosts) == 0) {
		return nil, errors.New(usage)
	}
	return managementAction(30*time.Second, func(ctx context.Context, sdk *sbx.Client) error {
		const maxSecret = 64 << 10
		if a.stdin == nil {
			return errors.New("secret value must be provided on stdin")
		}
		if file, ok := a.stdin.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
			return errors.New("pipe the secret value to stdin so it is not echoed in your terminal")
		}
		value, err := io.ReadAll(io.LimitReader(a.stdin, maxSecret+1))
		if err != nil {
			return err
		}
		if len(value) > maxSecret {
			return errors.New("secret exceeds 64 KiB")
		}
		material := strings.TrimSuffix(strings.TrimSuffix(string(value), "\n"), "\r")
		if material == "" {
			return errors.New("secret value from stdin is empty")
		}
		var secretMaterial sbx.SecretMaterial
		if token {
			secretMaterial = sbx.TokenMaterial(*service, material)
		} else {
			secretMaterial = sbx.CustomMaterial(material, injection)
		}
		secret, err := sdk.Secrets.Create(ctx, args[0], secretMaterial)
		if err != nil {
			return err
		}
		return a.printJSON(secret.Info())
	}), nil
}
