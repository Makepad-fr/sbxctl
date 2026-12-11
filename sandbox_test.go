package main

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

func (b *fakeBackend) List(context.Context) ([]listedSandbox, error) {
	return []listedSandbox{{"one", "example", "running"}}, nil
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

func TestCLI(t *testing.T) {
	var out bytes.Buffer
	client := &fakeBackend{created: &fakeBox{}}
	app := application{store: contextStore(t.TempDir()), stdout: &out, stderr: io.Discard, backend: func(path string) (backend, error) {
		if path != "/tmp/example.sock" {
			t.Fatalf("wrong endpoint %q", path)
		}
		return client, nil
	}}
	for _, args := range [][]string{{"context", "create", "local", "--socket", "/tmp/example.sock"}, {"context", "use", "local"}, {"ls", "--json"}, {"run", "--", "echo", "--help"}} {
		code, err := app.run(context.Background(), args)
		if code != 0 || err != nil {
			t.Fatalf("%v: %d %v", args, code, err)
		}
	}
	if !strings.Contains(out.String(), `"name":"example"`) || !reflect.DeepEqual(client.created.args, []string{"echo", "--help"}) {
		t.Fatalf("output %s; args %v", out.String(), client.created.args)
	}
	for _, args := range [][]string{{"run", "echo"}, {"run", "--timeout", "0", "--", "true"}, {"run", "--timeout", "9223372036854775807", "--", "true"}, {"--context", "missing", "ls"}, {"ls", "--unknown"}} {
		if code, err := app.run(context.Background(), args); code == 0 || err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

func TestCreateFailure(t *testing.T) {
	client := &fakeBackend{createErr: errors.New("not signed in")}
	code, err := runBox(context.Background(), client, "", []string{"true"}, time.Second, io.Discard, io.Discard)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Fatalf("%d %v", code, err)
	}
}
