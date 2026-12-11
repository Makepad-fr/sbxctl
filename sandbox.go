package sbxctl

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	sbx "github.com/docker/sandbox-sdk/go"
)

// Sandbox describes a sandbox returned in the daemon inventory.
type Sandbox struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type box interface {
	ID() string
	Run(context.Context, []string, io.Writer, io.Writer) error
	Delete(context.Context) error
}

type backend interface {
	List(context.Context) ([]Sandbox, error)
	Create(context.Context, string, string) (box, error)
}

type sdkBackend struct{ client *sbx.Client }
type sdkBox struct{ box *sbx.Sandbox }

func newBackend(socket string) (sdkBackend, error) {
	client, err := sbx.NewLocalClient(sbx.WithSocketPath(socket))
	if err != nil {
		return sdkBackend{}, err
	}
	return sdkBackend{client}, nil
}

func (b sdkBackend) List(ctx context.Context) ([]Sandbox, error) {
	result := []Sandbox{}
	for item, err := range b.client.Sandboxes.List(ctx, sbx.SandboxListOptions{}) {
		if err != nil {
			return nil, err
		}
		result = append(result, Sandbox{item.ID(), item.DisplayName(), string(item.Status())})
	}
	return result, nil
}

func (b sdkBackend) Create(ctx context.Context, name, kit string) (box, error) {
	opts := []sbx.CreateOption{sbx.WithDisplayName(name), sbx.WithoutAutomaticBinding()}
	if kit != "" {
		opts = append(opts, sbx.WithKit(kit))
	}
	created, err := b.client.Sandboxes.Create(ctx, opts...)
	if err != nil {
		return nil, err
	}
	return sdkBox{created}, nil
}

func (b sdkBox) ID() string                       { return b.box.ID() }
func (b sdkBox) Delete(ctx context.Context) error { return b.box.Delete(ctx) }
func (b sdkBox) Run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	command := b.box.Command(args[0], args[1:]...)
	command.Stdout, command.Stderr = stdout, stderr
	return command.Run(ctx)
}

func runBox(ctx context.Context, client backend, kit string, args []string, timeout time.Duration, stdout, stderr io.Writer) (code int, err error) {
	name := "sbxctl-" + strings.ToLower(rand.Text())
	createCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	created, createErr := client.Create(createCtx, name, kit)
	cancel()
	if createErr != nil {
		return 1, fmt.Errorf("create sandbox %s: %w", name, createErr)
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
		defer cancel()
		if cleanupErr := created.Delete(cleanupCtx); cleanupErr != nil {
			code = 1
			err = errors.Join(err, fmt.Errorf("delete sandbox %s (%s): %w", name, created.ID(), cleanupErr))
		}
	}()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	err = created.Run(runCtx, args, stdout, stderr)
	if err == nil {
		return 0, nil
	}
	var exit *sbx.ExitError
	if errors.As(err, &exit) {
		if exit.ExitCode >= 0 && exit.ExitCode <= 255 {
			return exit.ExitCode, nil
		}
	}
	return 1, fmt.Errorf("run command in %s: %w", name, err)
}
