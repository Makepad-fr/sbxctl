# sbxctl

An independent Go CLI and library for Docker Sandboxes. Save named contexts for a local daemon or a daemon on a host you manage, then list sandboxes or run a command in a disposable sandbox.

Create and select an SSH context, then list sandboxes and run a command from your laptop. The SSH terminal shows the sandbox appearing during the run and disappearing when the command exits.

![The client creates and lists SSH contexts, selects build-box, lists sandboxes, and runs a command. The SSH host shows the sandbox during the run and confirms cleanup.](docs/usage.gif)

## Install

On your macOS or Linux client, install Go 1.27 or later, then run:

```sh
go install github.com/Makepad-fr/sbxctl/cmd/sbxctl@main
```

Add Go's binary directory to your `PATH`. This is the directory reported by `go env GOBIN` or, if that is empty, the `bin` directory under the first path reported by `go env GOPATH`. Check the installation with:

```sh
sbxctl --help
```

## Set up the sandbox host

The machine that hosts the sandboxes needs a running [Docker Sandboxes daemon](https://docs.docker.com/ai/sandboxes/install/) with the experimental local API enabled. The examples were tested with [sbx v0.56.0](https://github.com/docker/sbx-releases/releases/tag/v0.56.0). The [Docker Sandboxes Go SDK](https://github.com/docker/sandbox-sdk) is experimental and may change between releases.

On a dedicated test daemon running sbx v0.56.0, enable the API and restart the daemon. Use the socket path reported by `sbx daemon status`, without a `unix://` prefix.

```sh
sbx settings set platform.allowExperimentalFeatures true
sbx settings set feature.runtime-backend true
sbx settings set feature.public-api true
sbx daemon restart
sbx daemon status
```

## Use the CLI

### Save an SSH context

Configure an OpenSSH alias and verify its host key. The SSH account needs access to the daemon socket, and the server needs to allow Unix socket forwarding. Substitute your SSH alias for `build-box`.

```sh
sbxctl context create build-box --ssh build-box
```

### Run a command

List your saved contexts, select the host, check its sandbox inventory, and run a command.

```sh
sbxctl context ls
sbxctl context use build-box
sbxctl ls
sbxctl run -- uname -sm
```

`context create` runs `sbx daemon status --format json` over SSH and saves the reported socket path. The SSH account needs `sbx` on its path for discovery. Use `--socket PATH` to provide the remote Unix socket explicitly and skip discovery. Add `--ssh-config FILE` to use a specific OpenSSH config file.

For a local context, leave out `--ssh` and provide the local socket with `--socket PATH`.

Select a context with `--context NAME` before the command, via `SANDBOX_CONTEXT`, or with `context use`, in that order. Both list commands support `--json`. Contexts are saved under `$XDG_CONFIG_HOME/sandbox-context` or `~/.config/sandbox-context`.

`run` creates a sandbox with no workspace mount or automatic credential binding, streams stdout and stderr separately, returns the guest exit code, and deletes the sandbox. `--kit REF` chooses a kit. `--timeout SECONDS` sets the guest command deadline, which defaults to 60 seconds.

## Use sbxctl as a Go library

Import `github.com/Makepad-fr/sbxctl` to use the client in your own Go module. Pass an endpoint directly to `NewClient`, then use `List` or `Run`. The library works independently of the CLI and its saved contexts. Leave `Host` empty to use a local socket.

```go
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Makepad-fr/sbxctl"
)

func main() {
	client, err := sbxctl.NewClient(sbxctl.Endpoint{
		Host:   "build-box",
		Socket: "/absolute/path/to/sandboxd.sock",
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	code, err := client.Run(context.Background(), []string{"uname", "-sm"}, sbxctl.RunOptions{
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(code)
}
```

A nonzero guest exit code is a normal result. API, execution transport, and cleanup failures return a Go error.

## Tests

```sh
go test -race ./...
go vet ./...
```

Run the live CLI integration tests against dedicated daemons. They run a command, check its output and exit status, and verify that the sandbox inventory is unchanged.

```sh
SBXCTL_LIVE_SOCKET=/absolute/path/to/sandboxd.sock \
  go test ./cmd/sbxctl -run '^TestLive$' -v

SBXCTL_LIVE_SSH=build-box \
  go test ./cmd/sbxctl -run '^TestLiveSSH$' -v
```

Set `SBXCTL_LIVE_REMOTE_SOCKET` to test an explicit socket override, `SBXCTL_LIVE_SSH_CONFIG` for an alternate SSH config, or `SBXCTL_LIVE_ARCH` to assert the guest architecture.

## License

[Apache License 2.0](LICENSE). See [NOTICE](NOTICE) for the Docker Sandboxes SDK attribution.
