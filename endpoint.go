package sbxctl

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

func sshOptions(config Endpoint) []string {
	args := []string{}
	if config.SSHConfig != "" {
		args = append(args, "-F", config.SSHConfig)
	}
	return append(args, "-S", "none",
		"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ForwardAgent=no",
		"-o", "ForwardX11=no", "-o", "PermitLocalCommand=no", "-o", "ForkAfterAuthentication=no",
		"-o", "ConnectTimeout=10")
}

func sshArguments(config Endpoint, local string) []string {
	return append(sshOptions(config), "-NT",
		"-o", "ExitOnForwardFailure=yes",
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

func withEndpoint(ctx context.Context, config Endpoint, action func(string) error) (retErr error) {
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

// Endpoint identifies a Docker Sandboxes daemon. Socket is absolute on the
// daemon host. With Host set, an OpenSSH Unix socket forward carries the API
// traffic. SSHConfig optionally overrides the OpenSSH client configuration.
type Endpoint struct {
	Socket    string `json:"socket"`
	Host      string `json:"host,omitempty"`
	SSHConfig string `json:"sshConfig,omitempty"`
}

var sshHost = regexp.MustCompile(`^(?:[a-zA-Z0-9_][a-zA-Z0-9_.-]*@)?[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// Validate checks that the endpoint can be used as a local or SSH socket.
func (config Endpoint) Validate() error {
	if !filepath.IsAbs(config.Socket) || strings.ContainsAny(config.Socket, "\r\n\x00") {
		return errors.New("socket requires an absolute Unix socket path")
	}
	if err := config.validateSSH(); err != nil {
		return err
	}
	if config.Host != "" && strings.ContainsAny(config.Socket, ":%") {
		return errors.New("remote socket paths cannot contain colons or percent signs")
	}
	return nil
}

func (config Endpoint) validateSSH() error {
	if config.Host != "" && !sshHost.MatchString(config.Host) {
		return errors.New("SSH host requires a hostname or SSH config alias, optionally prefixed with a username")
	}
	if config.SSHConfig != "" && (config.Host == "" || !filepath.IsAbs(config.SSHConfig) || strings.ContainsAny(config.SSHConfig, "\r\n\x00")) {
		return errors.New("SSH config requires an SSH host and an absolute config path")
	}
	return nil
}
