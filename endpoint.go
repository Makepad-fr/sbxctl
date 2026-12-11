package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func sshArguments(config endpointConfig, local string) []string {
	args := []string{}
	if config.SSHConfig != "" {
		args = append(args, "-F", config.SSHConfig)
	}
	return append(args, "-NT", "-S", "none",
		"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ForwardAgent=no",
		"-o", "ForwardX11=no", "-o", "PermitLocalCommand=no", "-o", "ForkAfterAuthentication=no",
		"-o", "ExitOnForwardFailure=yes", "-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=2",
		"-L", local+":"+config.Socket, "--", config.Host)
}

// SSH diagnostics are read only after Wait, or after the readiness loop has
// observed that Wait returned. Keep only the tail.
type diagnostics []byte

func (d *diagnostics) Write(b []byte) (int, error) {
	const limit = 4096
	n := len(b)
	if n >= limit {
		*d = append((*d)[:0], b[n-limit:]...)
		return n, nil
	}
	if extra := len(*d) + n - limit; extra > 0 {
		copy(*d, (*d)[extra:])
		*d = (*d)[:len(*d)-extra]
	}
	*d = append(*d, b...)
	return n, nil
}

func withEndpoint(ctx context.Context, config endpointConfig, action func(string) error) (retErr error) {
	if config.Host == "" {
		return action(config.Socket)
	}
	// Keep the path short enough for macOS Unix sockets and private to this process.
	dir, err := os.MkdirTemp("/tmp", "sbxctl-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	local := filepath.Join(dir, "daemon.sock")
	// The tunnel must outlive cancellation until the sandbox cleanup completes.
	cmd := exec.Command("ssh", sshArguments(config, local)...)
	cmd.WaitDelay = 2 * time.Second
	var log diagnostics
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start SSH: %w", err)
	}
	done := make(chan struct{})
	var waitErr error
	go func() { waitErr = cmd.Wait(); close(done) }()
	defer func() {
		select {
		case <-done:
		default:
			_ = cmd.Process.Signal(syscall.SIGTERM)
			timer := time.NewTimer(2 * time.Second)
			defer timer.Stop()
			select {
			case <-done:
			case <-timer.C:
				_ = cmd.Process.Kill()
				<-done
			}
		}
		if detail := strings.TrimSpace(string(log)); retErr != nil && detail != "" {
			retErr = fmt.Errorf("%w\nSSH: %s", retErr, detail)
		}
	}()
	ready, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return fmt.Errorf("SSH tunnel exited before it was ready: %v", waitErr)
		case <-ready.Done():
			return fmt.Errorf("waiting for SSH socket: %w", context.Cause(ready))
		case <-ticker.C:
			info, err := os.Lstat(local)
			if err == nil && info.Mode()&os.ModeSocket != 0 {
				cancel()
				return action(local)
			}
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
}
