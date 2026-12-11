package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSSHArguments(t *testing.T) {
	config := endpointConfig{Host: "user@build-box", Socket: "/remote path/d.sock", SSHConfig: "/custom config"}
	args := sshArguments(config, "/tmp/example.sock")
	for _, option := range []string{"-NT", "BatchMode=yes", "StrictHostKeyChecking=yes", "ForwardAgent=no", "ExitOnForwardFailure=yes"} {
		if !slices.Contains(args, option) {
			t.Fatalf("no %s in %v", option, args)
		}
	}
	if !slices.Equal(args[:2], []string{"-F", config.SSHConfig}) || !slices.Equal(args[len(args)-4:], []string{"-L", "/tmp/example.sock:" + config.Socket, "--", config.Host}) {
		t.Fatalf("arguments: %v", args)
	}
}

func TestRemoteContextValidationAndStorage(t *testing.T) {
	store := contextStore(t.TempDir())
	good := endpointConfig{Socket: "/remote path/d.sock", Host: "user@build-box", SSHConfig: "/absolute/ssh config"}
	if err := store.create("remote", good); err != nil {
		t.Fatal(err)
	}
	got, err := store.read("remote")
	if err != nil || got != good {
		t.Fatalf("config: %+v %v", got, err)
	}
	for _, cfg := range []endpointConfig{
		{Socket: "/tmp/s", Host: "-oProxyCommand=bad"},
		{Socket: "/tmp/s", Host: "a@b@c"},
		{Socket: "/tmp/a:b", Host: "alias"},
		{Socket: "/tmp/%h", Host: "alias"},
		{Socket: "/tmp/s", SSHConfig: "/config"},
		{Socket: "/tmp/s", Host: "alias", SSHConfig: "relative"},
	} {
		if err := validateEndpoint(cfg); err == nil {
			t.Fatalf("accepted %+v", cfg)
		}
	}
}

func fakeSSH(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "forward")
	t.Setenv("SBXCTL_TEST_FORWARD", file)
	t.Setenv("PATH", dir)
	body := `#!/bin/sh
while [ "$#" -gt 0 ]; do
 if [ "$1" = "-L" ]; then shift; printf '%s' "${1%%:*}" > "$SBXCTL_TEST_FORWARD"; fi
 shift
done
` + script
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestRemoteHostKeyFailureCleansUp(t *testing.T) {
	path := fakeSSH(t, "echo 'Host key verification failed.' >&2\nexit 255\n")
	err := withEndpoint(context.Background(), endpointConfig{Host: "host", Socket: "/tmp/r.sock"}, func(string) error {
		t.Fatal("untrusted connection reached callback")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "Host key verification failed.") {
		t.Fatalf("error: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(string(data))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary tunnel directory exists: %v", err)
	}
}

func TestTunnelCallbackAndCleanup(t *testing.T) {
	file := fakeSSH(t, "trap 'exit 0' TERM\nwhile :; do /bin/sleep 0.1; done\n")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	listenerDone := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			data, err := os.ReadFile(file)
			if err == nil && len(data) > 0 {
				listener, err := net.Listen("unix", string(data))
				if err != nil {
					listenerDone <- err
					return
				}
				<-ctx.Done()
				_ = listener.Close()
				listenerDone <- nil
				return
			}
			select {
			case <-ctx.Done():
				listenerDone <- ctx.Err()
				return
			case <-ticker.C:
			}
		}
	}()
	var path string
	failure := errors.New("backend unavailable")
	err := withEndpoint(ctx, endpointConfig{Host: "host", Socket: "/tmp/r.sock"}, func(socket string) error {
		path = socket
		return failure
	})
	cancel()
	if listenErr := <-listenerDone; listenErr != nil {
		t.Fatal(listenErr)
	}
	if !errors.Is(err, failure) || path == "" {
		t.Fatalf("callback result: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tunnel directory exists: %v", err)
	}
}
