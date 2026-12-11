# sbxctl

Private Go command-line client for Docker Sandboxes. It uses Docker's experimental Go SDK and the daemon's `/v0` API.

## Local use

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

Both listings accept `--json`. `run` creates a disposable mountless sandbox, writes stdout and stderr separately, returns the command's exit code and deletes the sandbox. The command deadline defaults to 60 seconds and can be changed with `--timeout SECONDS`. `--kit REF` selects a workload kit. Automatic credential binding is disabled. Start with a shell workload for commands that need no provider credentials.

```sh
go test -race ./...
go vet ./...
```
