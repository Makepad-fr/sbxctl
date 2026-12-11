package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Makepad-fr/sbxctl"
)

// Run against an isolated daemon so other users' sandbox changes do not affect
// the before/after comparison.
func TestLive(t *testing.T) {
	socket := os.Getenv("SBXCTL_LIVE_SOCKET")
	if socket == "" {
		t.Skip("set SBXCTL_LIVE_SOCKET for a live daemon")
	}
	verifyLive(t, sbxctl.Endpoint{Socket: socket})
}

func TestLiveSSH(t *testing.T) {
	config := sbxctl.Endpoint{Host: os.Getenv("SBXCTL_LIVE_SSH"), Socket: os.Getenv("SBXCTL_LIVE_REMOTE_SOCKET"), SSHConfig: os.Getenv("SBXCTL_LIVE_SSH_CONFIG")}
	if config.Host == "" {
		t.Skip("set SBXCTL_LIVE_SSH for a live daemon")
	}
	verifyLive(t, config)
}

func verifyLive(t *testing.T, config sbxctl.Endpoint) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	var stdout, stderr bytes.Buffer
	app := application{store: contextStore(t.TempDir()), stdout: &stdout, stderr: &stderr, newClient: newClient}
	createArgs := []string{"context", "create", "live"}
	if config.Host != "" {
		createArgs = append(createArgs, "--ssh", config.Host)
	}
	if config.Socket != "" {
		createArgs = append(createArgs, "--socket", config.Socket)
	}
	if config.SSHConfig != "" {
		createArgs = append(createArgs, "--ssh-config", config.SSHConfig)
	}
	if code, err := app.run(ctx, createArgs); code != 0 || err != nil {
		t.Fatalf("create context: code %d, error %v", code, err)
	}
	run := func(args ...string) (int, string, string) {
		t.Helper()
		stdout.Reset()
		stderr.Reset()
		code, err := app.run(ctx, append([]string{"--context", "live"}, args...))
		if err != nil {
			t.Fatalf("%v: %v; stderr=%q", args, err, stderr.String())
		}
		return code, stdout.String(), stderr.String()
	}
	inventory := func() map[string]bool {
		t.Helper()
		code, data, _ := run("ls", "--json")
		var boxes []sbxctl.Sandbox
		if code != 0 || json.Unmarshal([]byte(data), &boxes) != nil {
			t.Fatalf("ls: %d %q", code, data)
		}
		ids := map[string]bool{}
		for _, box := range boxes {
			ids[box.ID] = true
		}
		return ids
	}
	before := inventory()
	code, out, errOut := run("run", "--kit", "docker.io/sbx/shell:latest", "--", "sh", "-c", "uname -sm; echo go-sbxctl; echo sdk-stderr >&2; exit 7")
	if code != 7 || !strings.HasPrefix(out, "Linux ") || !strings.HasSuffix(out, "\ngo-sbxctl\n") || errOut != "sdk-stderr\n" {
		t.Fatalf("exec: %d %q %q", code, out, errOut)
	}
	if expected := os.Getenv("SBXCTL_LIVE_ARCH"); expected != "" && !strings.HasPrefix(out, "Linux "+expected+"\n") {
		t.Fatalf("wrong guest architecture: %s", out)
	}
	if after := inventory(); !reflect.DeepEqual(before, after) {
		t.Fatalf("inventory changed: %v -> %v", before, after)
	}
}
