package sbxctl

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	sbx "github.com/docker/sandbox-sdk/go"
)

type fakeBackend struct {
	created   *fakeBox
	createErr error
	kit       string
}

func (b *fakeBackend) List(context.Context) ([]Sandbox, error) {
	return []Sandbox{{"one", "example", "running"}}, nil
}
func (b *fakeBackend) Create(_ context.Context, _, kit string) (box, error) {
	b.kit = kit
	return b.created, b.createErr
}

type fakeBox struct {
	runErr, deleteErr error
	cleanupErr        error
	deleted           bool
	args              []string
}

func (b *fakeBox) ID() string { return "test-id" }
func (b *fakeBox) Run(_ context.Context, args []string, out, errOut io.Writer) error {
	b.args = args
	fmt.Fprint(out, "stdout\n")
	fmt.Fprint(errOut, "stderr\n")
	return b.runErr
}
func (b *fakeBox) Delete(ctx context.Context) error {
	b.deleted = true
	b.cleanupErr = ctx.Err()
	return b.deleteErr
}

func TestRunBox(t *testing.T) {
	for _, tc := range []struct {
		name              string
		runErr, deleteErr error
		code              int
		message           string
	}{
		{name: "success"},
		{name: "guest failure", runErr: &sbx.ExitError{ProcessExit: sbx.ProcessExit{ExitCode: 7}}, code: 7},
		{name: "cancels without cancelling cleanup", runErr: context.Canceled, code: 1, message: "context canceled"},
		{name: "cleanup failure", deleteErr: errors.New("connection lost"), code: 1, message: "delete sandbox"},
		{name: "both failures", runErr: errors.New("exec error"), deleteErr: errors.New("delete error"), code: 1, message: "delete error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			created := &fakeBox{runErr: tc.runErr, deleteErr: tc.deleteErr}
			client := &fakeBackend{created: created}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if errors.Is(tc.runErr, context.Canceled) {
				cancel()
			}
			var stdout, stderr bytes.Buffer
			args := []string{"printf", "spaces & $xyz", "--flag"}
			code, err := runBox(ctx, client, "docker.io/sbx/shell:latest", args, time.Second, &stdout, &stderr)
			if code != tc.code || (err != nil) != (tc.message != "") || (err != nil && !strings.Contains(err.Error(), tc.message)) {
				t.Fatalf("result: %d %v", code, err)
			}
			if !created.deleted || created.cleanupErr != nil {
				t.Fatalf("cleanup: %t %v", created.deleted, created.cleanupErr)
			}
			if stdout.String() != "stdout\n" || stderr.String() != "stderr\n" || !reflect.DeepEqual(created.args, args) || client.kit != "docker.io/sbx/shell:latest" {
				t.Fatalf("command or streams altered")
			}
		})
	}
}

func TestCreateFailure(t *testing.T) {
	client := &fakeBackend{createErr: errors.New("not signed in")}
	code, err := runBox(context.Background(), client, "", []string{"true"}, time.Second, io.Discard, io.Discard)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Fatalf("%d %v", code, err)
	}
}
