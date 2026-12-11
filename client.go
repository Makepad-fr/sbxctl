// Package sbxctl manages Docker Sandboxes and runs commands on a local daemon or a daemon reached over OpenSSH.
package sbxctl

import (
	"context"
	"errors"
	"io"
	"time"

	sbx "github.com/docker/sandbox-sdk/go"
)

// Client uses the configured endpoint for each operation. Its zero value is
// invalid; use NewClient. A client can be used by multiple goroutines.
type Client struct {
	endpoint Endpoint
	local    *sbx.Client
}

// NewClient validates the endpoint. Connections are opened on demand.
// A local client reuses its HTTP transport and an SSH client opens a tunnel
// for each operation.
func NewClient(endpoint Endpoint) (*Client, error) {
	if err := endpoint.Validate(); err != nil {
		return nil, err
	}
	client := &Client{endpoint: endpoint}
	if endpoint.Host == "" {
		local, err := newBackend(endpoint.Socket)
		if err != nil {
			return nil, err
		}
		client.local = local.client
	}
	return client, nil
}

// List returns the daemon's current sandbox inventory.
func (c *Client) List(ctx context.Context) ([]Sandbox, error) {
	var sandboxes []Sandbox
	err := c.withBackend(ctx, func(b backend) error {
		var err error
		sandboxes, err = b.List(ctx)
		return err
	})
	return sandboxes, err
}

// RunOptions configures a disposable sandbox and its command. A zero Timeout
// gives the command one minute after sandbox creation. Nil writers discard output.
type RunOptions struct {
	Kit     string
	Timeout time.Duration
	Stdout  io.Writer
	Stderr  io.Writer
}

// Run creates a sandbox with no workspace mount or automatic credential
// binding, executes args directly, and deletes the sandbox. A guest exit status,
// including a nonzero status, is returned with a nil error. Connection,
// execution, and cleanup failures return an error and an exit code of 1.
// Cleanup gets a separate deadline and continues after caller cancellation.
// Stdout and Stderr may be written concurrently. Callers sharing a writer
// between both streams should use one that supports concurrent writes.
func (c *Client) Run(ctx context.Context, args []string, options RunOptions) (int, error) {
	if len(args) == 0 || args[0] == "" {
		return 1, errors.New("command requires an executable")
	}
	if options.Timeout < 0 {
		return 1, errors.New("command timeout cannot be negative")
	}
	if options.Timeout == 0 {
		options.Timeout = time.Minute
	}
	if options.Stdout == nil {
		options.Stdout = io.Discard
	}
	if options.Stderr == nil {
		options.Stderr = io.Discard
	}

	var code int
	err := c.withBackend(ctx, func(b backend) error {
		var err error
		code, err = runBox(ctx, b, options.Kit, args, options.Timeout, options.Stdout, options.Stderr)
		return err
	})
	if err != nil {
		return 1, err
	}
	return code, nil
}

func (c *Client) withBackend(ctx context.Context, action func(backend) error) error {
	return c.WithSDK(ctx, func(client *sbx.Client) error {
		return action(sdkBackend{client})
	})
}

// WithSDK runs action with the official Go SDK connected to this endpoint.
// On SSH endpoints the tunnel stays open until action returns. Complete all
// requests, streams and use of returned resource handles inside the callback.
// Pass ctx to SDK methods to bound requests and respond to cancellation.
func (c *Client) WithSDK(ctx context.Context, action func(*sbx.Client) error) error {
	if c.endpoint.Socket == "" {
		return errors.New("client must be initialized with NewClient")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.local != nil {
		return action(c.local)
	}
	return withEndpoint(ctx, c.endpoint, func(socket string) error {
		client, err := newBackend(socket)
		if err != nil {
			return err
		}
		return action(client.client)
	})
}
