# sbxctl

Private Go command-line client for Docker Sandboxes. It uses Docker's experimental Go SDK and the daemon's `/v0` API.

## Setup

Requires Go 1.27 or later and a Unix Docker Sandboxes daemon with its experimental runtime and public API enabled. The integration tests use sbx 0.56.0. Use a dedicated test daemon while evaluating this API. Sandboxes created under the experimental runtime can have compatibility constraints when switching runtime versions.

```sh
go build -o sbxctl .
./sbxctl context create laptop --socket '/absolute/path/to/sandboxd.sock'
./sbxctl context use laptop
./sbxctl context ls
./sbxctl ls
./sbxctl run -- uname -sm
```

Use the socket path from `sbx daemon status`, without the `unix://` prefix. Select a context per command with `--context NAME` or set `SANDBOX_CONTEXT`. Explicit selection wins over the environment variable, which wins over the saved selection. Contexts are kept in `$XDG_CONFIG_HOME/sandbox-context` or `~/.config/sandbox-context` and preserve the original private prototype's format.

## Remote hosts

The remote host must have its own running daemon with the experimental runtime and API enabled. Configure an SSH alias, key authentication, and a verified host key first. The SSH account needs Unix-socket access, and the server must permit Unix-socket forwarding.

For the dedicated sbx 0.56.0 daemon used in validation, the settings were:

```sh
sbx settings set platform.allowExperimentalFeatures true
sbx settings set feature.runtime-backend true
sbx settings set feature.public-api true
sbx daemon restart
```

The daemon must report a running Runtime backend. Enable these settings on the daemon host rather than on the client machine.

```sh
./sbxctl context create build-box --ssh build-box --socket /absolute/remote/path/to/sandboxd.sock
./sbxctl context use build-box
./sbxctl ls --json
./sbxctl run -- uname -sm
```

All API calls run from the client through a temporary OpenSSH Unix-socket forward. There is no remote CLI command or server-side sbxctl installation. Use `--ssh-config /absolute/path` when you need an alternate SSH configuration file.

## Execution

Both listings accept `--json`. `run` creates a disposable mountless sandbox, writes stdout and stderr separately, returns the command's exit code and deletes the sandbox. The command deadline defaults to 60 seconds and can be changed with `--timeout SECONDS`. `--kit REF` selects a workload kit. Automatic credential binding is disabled. Start with a shell workload for commands that need no provider credentials.

```sh
go test -race ./...
go vet ./...
```

To run the live integration tests against dedicated daemons:

```sh
SBXCTL_LIVE_SOCKET=/absolute/path/to/sandboxd.sock go test -run '^TestLive$' -v
SBXCTL_LIVE_SSH=build-box SBXCTL_LIVE_REMOTE_SOCKET=/absolute/remote/path/to/sandboxd.sock \
  go test -run '^TestLiveSSH$' -v
```

Optionally set `SBXCTL_LIVE_SSH_CONFIG` for the SSH client or `SBXCTL_LIVE_ARCH` to assert the guest architecture. The live tests use a shell kit and compare the sandbox inventory before and after each run.
