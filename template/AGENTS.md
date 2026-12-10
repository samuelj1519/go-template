# Agent instructions

Before editing, check the working directory, Git branch, existing uncommitted changes, and task scope. Read `CONTRIBUTING.md` when present, and preserve other contributors' changes.

## Project layout

- Put CLI argument parsing, signals, and I/O in `cmd/app`, and transport-independent logic in `internal/` (starting with `internal/text`).
- Read `docs/architecture.md` when adding packages or changing module boundaries.
- Read `docs/conventions.md` for Go coding conventions and verification commands.

## Checks and done criteria

- Add or update tests whenever behavior changes. Iterate quickly with `go test -race ./internal/...` or `./cmd/...`.
- Before finishing, run `go run ./tools/check` (`gofmt`, `go vet`, `golangci-lint`, `go test -race`) and ensure it passes with zero errors.
- Run `go run ./tools/check fmt` to auto-format, and `go run ./tools/check vuln` on demand or before releases.
- For changes to package boundaries, public APIs, or security-sensitive paths, run a fresh-context read-only review on the final diff.

## Confirm before acting

Confirm with the user before:
- Committing, pushing, publishing, or running other remote Git operations.
- Adding third-party dependencies or changing license terms.
- Reading or modifying real/production data.
