package sbxctl

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestResolveSSHSocket(t *testing.T) {
	for _, tc := range []struct {
		name, script, socket, wantError string
	}{
		{
			name:   "status after shell banner with spaced path",
			script: "printf '%s\n' 'shell startup message' '" + socketStatusMarker + "' '{\"status\":\"running\",\"socket\":\"unix:///path with spaces/sandboxd.sock\"}'",
			socket: "/path with spaces/sandboxd.sock",
		},
		{
			name:   "absolute path without scheme",
			script: "printf '%s\n' '" + socketStatusMarker + "' '{\"socket\":\"/tmp/sandboxd.sock\"}'",
			socket: "/tmp/sandboxd.sock",
		},
		{
			name:      "missing marker",
			script:    "printf '%s\n' '{\"socket\":\"/tmp/incorrect.sock\"}'",
			wantError: "missing status output",
		},
		{
			name:      "invalid JSON",
			script:    "printf '%s\n' '" + socketStatusMarker + "' 'not json'",
			wantError: "decode sbx daemon status",
		},
		{
			name:      "missing socket",
			script:    "printf '%s\n' '" + socketStatusMarker + "' '{\"status\":\"stopped\"}'",
			wantError: "did not report a socket",
		},
		{
			name:      "rejected forward path",
			script:    "printf '%s\n' '" + socketStatusMarker + "' '{\"socket\":\"unix:///tmp/%n.sock\"}'",
			wantError: "invalid socket",
		},
		{
			name:      "non Unix socket",
			script:    "printf '%s\n' '" + socketStatusMarker + "' '{\"socket\":\"tcp://localhost:9000\"}'",
			wantError: "absolute Unix socket path",
		},
		{
			name:      "status command unavailable",
			script:    "printf '%s\n' 'sbx: command not found' >&2; exit 127",
			wantError: "sbx: command not found",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeSSH(t, tc.script+"\n")
			resolved, err := (Endpoint{Host: "build-box", SSHConfig: "/tmp/test-config"}).ResolveSocket(t.Context())
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) || !strings.Contains(err.Error(), "--socket") {
					t.Fatalf("want actionable error containing %q, got %v", tc.wantError, err)
				}
				return
			}
			if err != nil || resolved != (Endpoint{Host: "build-box", Socket: tc.socket, SSHConfig: "/tmp/test-config"}) {
				t.Fatalf("resolve socket: %+v, %v", resolved, err)
			}
		})
	}
}

func TestResolveSocketOverrideAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	explicit := Endpoint{Host: "build-box", Socket: "/remote/explicit.sock"}
	if actual, err := explicit.ResolveSocket(ctx); err != nil || actual != explicit {
		t.Fatalf("override should work without an SSH connection: %+v, %v", actual, err)
	}
	if _, err := (Endpoint{Host: "build-box"}).ResolveSocket(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled discovery: %v", err)
	}
	for _, endpoint := range []Endpoint{{}, {Host: "-invalid"}, {Host: "build-box", SSHConfig: "relative"}} {
		if _, err := endpoint.ResolveSocket(ctx); err == nil || errors.Is(err, context.Canceled) {
			t.Fatalf("invalid endpoint should be rejected before discovery: %+v, %v", endpoint, err)
		}
	}
}
