package sbxctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const socketStatusMarker = "sbxctl-daemon-status-v1"

// ResolveSocket fills a missing SSH socket using sbx daemon status on the host.
// A supplied socket is validated without connecting. Local endpoints require
// an explicit socket.
func (config Endpoint) ResolveSocket(ctx context.Context) (Endpoint, error) {
	if config.Socket != "" || config.Host == "" {
		return config, config.Validate()
	}
	if err := config.validateSSH(); err != nil {
		return Endpoint{}, err
	}
	socket, err := discoverSSHSocket(ctx, config)
	if err != nil {
		return Endpoint{}, fmt.Errorf("discover socket on %q: %w (use --socket to set it explicitly)", config.Host, err)
	}
	config.Socket = socket
	if err := config.Validate(); err != nil {
		return Endpoint{}, fmt.Errorf("invalid socket from %q: %w (use --socket to set it explicitly)", config.Host, err)
	}
	return config, nil
}

func discoverSSHSocket(ctx context.Context, config Endpoint) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// The marker separates JSON from any startup messages sent by the shell.
	args := append(sshOptions(config), "-T", "-o", "ClearAllForwardings=yes",
		"-o", "RemoteCommand=none", "-o", "SessionType=default", "--", config.Host,
		"printf '%s\\n' "+socketStatusMarker+"; exec sbx daemon status --format json")
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.WaitDelay = 2 * time.Second
	var stdout, stderr diagnostics
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", context.Cause(ctx)
		}
		if detail := strings.TrimSpace(string(stderr)); detail != "" {
			return "", fmt.Errorf("SSH status command failed: %w: %s", err, detail)
		}
		return "", fmt.Errorf("SSH status command failed: %w", err)
	}
	_, data, ok := strings.Cut("\n"+string(stdout), "\n"+socketStatusMarker+"\n")
	if !ok {
		return "", errors.New("missing status output from sbx daemon status")
	}
	var status struct {
		Socket string `json:"socket"`
	}
	if err := json.Unmarshal([]byte(data), &status); err != nil {
		return "", fmt.Errorf("decode sbx daemon status: %w", err)
	}
	if status.Socket == "" {
		return "", errors.New("sbx daemon status did not report a socket")
	}
	return strings.TrimPrefix(status.Socket, "unix://"), nil
}
