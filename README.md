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

## Manage a persistent sandbox over SSH

After [saving an SSH context](#save-an-ssh-context), select it and create a named sandbox. The daemon must be running and expose the relevant SDK features.

```sh
sbxctl context use build-box
sbxctl create demo
sbxctl inspect demo
sbxctl exec demo -- uname -sm
```

`create` prints the sandbox ID. `inspect` shows its status and configuration, and `exec` runs a command inside it. Use the ID when multiple sandboxes share a name. Pass `--kit REF` to choose a workload kit, or `--context NAME` before a command to use a different host.

Stop the sandbox when you’re done for now, start it when you need it again, and remove it when you’re finished with it.

```sh
sbxctl stop demo
sbxctl start demo
sbxctl rm demo
```

Use `sbxctl ttl demo 30m` to reset its deadline to 30 minutes from now.

| Task | Commands |
| --- | --- |
| Start an interactive shell | `sbxctl exec dev --tty -- sh` |
| Start a process and attach later | `sbxctl exec dev --tty --detach -- sh` prints a process ID. Use `sbxctl attach dev PROCESS --tty` to connect. |
| Inspect or signal processes | `sbxctl process ls dev`, `sbxctl signal dev PROCESS TERM` |
| Publish and remove a TCP port on the sandbox host | `sbxctl port publish dev 8080`, `sbxctl port ls dev`, `sbxctl port inspect dev 8080`, `sbxctl port rm dev 8080` |
| Manage persistent volumes | `sbxctl volume create NAME`, `sbxctl volume ls`, `sbxctl volume inspect ID`, `sbxctl volume rename ID NAME`, `sbxctl volume rm ID` |
| Attach a volume when creating a sandbox | Use `sbxctl create NAME --kit REF --volume /sandbox/path=VOLUME_ID` with an optional volume path declared by the kit. |
| Inspect a kit or kit combination | `sbxctl kit resolve REF [REF ...]` |
| Manage stored secrets | `sbxctl secret ls`, `sbxctl secret inspect ID`, `sbxctl secret domains ID`, `sbxctl secret approve ID DOMAIN` |

`sbxctl exec` returns the guest exit code. Use `--timeout 30s` to bound an execution or attachment. Without `--tty`, `attach` follows output. With `--tty`, it connects the local terminal to a process that was started with a terminal.

To create a token secret, pipe the value to `sbxctl secret create NAME --service SERVICE`. For a custom header secret, pipe the value to `sbxctl secret create NAME --host DOMAIN --header HEADER`. To bind a stored credential at sandbox creation, use `--credential SERVICE=ID` with a service declared by the kit. Automatic credential binding is disabled.

## Use sbxctl as a Go library

Import `github.com/Makepad-fr/sbxctl` to use the client in your own Go module. Pass an endpoint directly to `NewClient`, then use `List` or `Run`. The library works independently of the CLI and its saved contexts. Use `client.WithSDK(ctx, action)` for the official Docker Go SDK operations through the same endpoint. Finish SDK requests and streams before the callback returns so the SSH tunnel stays open. Leave `Host` empty to use a local socket.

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
