# Architecture

The module path in `go.mod` is the import prefix for packages in this project. Use the repository's module path when creating the project and inspect it with `go list -m`. Package identifiers describe their responsibility: `main` is the executable entry and `text` owns the example rule. They do not need to match the repository or destination directory name.

`cmd/app` wires standard I/O into a testable `run(ctx, args, stdout)` entry point. It handles `--version` via `runtime/debug.ReadBuildInfo`, invokes `internal/text.Normalize`, and exits 1 with a stderr diagnostic on error. Keep default OS signal handling until the CLI performs cancelable work or cleanup, then wire `signal.NotifyContext` with a cancellation path.

`internal/text` holds transport-independent rules using the standard library. Put new transport or storage responsibilities outside this package and add packages under `internal/` when a concrete responsibility needs them. As the project grows, guard package dependency direction with a lightweight Go test using `go list` rather than rigid stdlib allowlists.

`tools/check` is a small standard-library verification CLI. It runs native `gofmt`, `go vet`, and `go test -race`, and launches pinned `golangci-lint` / `govulncheck` through `go run module@version` (overridable via `GOLANGCI_LINT_BIN` / `GOVULNCHECK_BIN`), keeping development tools out of the application's module graph.
