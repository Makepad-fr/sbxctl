package main

import (
	"bytes"
	"context"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/Makepad-fr/sbxctl"
	sbx "github.com/docker/sandbox-sdk/go"
)

type fakeClient struct {
	args    []string
	options sbxctl.RunOptions
}

func (c *fakeClient) List(context.Context) ([]sbxctl.Sandbox, error) {
	return []sbxctl.Sandbox{{ID: "one", Name: "example", Status: "running"}}, nil
}

func (c *fakeClient) Run(_ context.Context, args []string, options sbxctl.RunOptions) (int, error) {
	c.args = args
	c.options = options
	return 7, nil
}

func (c *fakeClient) WithSDK(context.Context, func(*sbx.Client) error) error {
	panic("unexpected SDK call")
}

func TestCLI(t *testing.T) {
	var out bytes.Buffer
	client := &fakeClient{}
	app := application{store: contextStore(t.TempDir()), stdout: &out, stderr: io.Discard, newClient: func(endpoint sbxctl.Endpoint) (sandboxClient, error) {
		if endpoint.Socket != "/tmp/example.sock" {
			t.Fatalf("wrong endpoint %q", endpoint.Socket)
		}
		return client, nil
	}}
	for _, args := range [][]string{{"context", "create", "local", "--socket", "/tmp/example.sock"}, {"context", "use", "local"}, {"ls", "--json"}, {"run", "--", "echo", "--help"}} {
		code, err := app.run(context.Background(), args)
		want := 0
		if args[0] == "run" {
			want = 7
		}
		if code != want || err != nil {
			t.Fatalf("%v: %d %v", args, code, err)
		}
	}
	if !strings.Contains(out.String(), `"name":"example"`) || !reflect.DeepEqual(client.args, []string{"echo", "--help"}) {
		t.Fatalf("output %s; args %v", out.String(), client.args)
	}
	for _, args := range [][]string{{"run", "echo"}, {"run", "--timeout", "0", "--", "true"}, {"run", "--timeout", "9223372036854775807", "--", "true"}, {"--context", "missing", "ls"}, {"ls", "--unknown"}} {
		if code, err := app.run(context.Background(), args); code == 0 || err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

func TestManagementRejectsInvalidArgumentsBeforeDialing(t *testing.T) {
	store := contextStore(t.TempDir())
	if err := store.create("test", sbxctl.Endpoint{Socket: "/tmp/example.sock"}); err != nil {
		t.Fatal(err)
	}
	app := application{
		store: store, envContext: "test", stdout: io.Discard, stderr: io.Discard,
		newClient: func(sbxctl.Endpoint) (sandboxClient, error) {
			t.Fatal("invalid arguments reached the daemon client")
			return nil, nil
		},
	}
	for _, args := range [][]string{
		{"create", "dev", "--volume", "relative=vol1"},
		{"create", "dev", "--credential", "missing-id"},
		{"ttl", "dev", "-1m"},
		{"exec", "dev", "echo"},
		{"exec", "dev", "--timeout", "-1s", "--", "echo"},
		{"attach", "dev"},
		{"signal", "dev", "proc1", "invalid"},
		{"port", "publish", "dev", "65536"},
		{"volume", "rename", "vol1"},
		{"kit", "resolve", "--help"},
		{"secret", "create", "token"},
		{"secret", "create", "token", "--service", "github", "--host", "example.invalid"},
	} {
		if code, err := app.run(t.Context(), args); code != 1 || err == nil {
			t.Errorf("%v: want an argument error, got code %d, error %v", args, code, err)
		}
	}
}
