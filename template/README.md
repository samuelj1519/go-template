# Go project

An MIT-licensed Go CLI template with a standard-library text normalization example.

Requires Go 1.27.5 and a C compiler for the race detector (`-race`).

```sh
go run ./cmd/app "  Hello WORLD  "
go run ./cmd/app --version
go run ./tools/check
go run ./tools/check fmt
go run ./tools/check vuln
```

The CLI prints `hello world`. Empty input or a failed stdout write prints a diagnostic to stderr and exits 1 (except Unix `SIGPIPE` on a closed pipe).
`go run ./tools/check` runs `gofmt`, `go vet ./...`, `golangci-lint run`, and `go test -race ./...`. `go run ./tools/check vuln` runs `govulncheck ./...` on demand or before releases.

`cmd/app` owns CLI wiring and I/O; `internal/text` owns pure rules; `tools/check` owns checks. See [architecture](docs/architecture.md) and [conventions](docs/conventions.md).

Enable optional fast pre-commit checks (`gofmt` and `go vet ./...`, no tool downloads):

```sh
chmod +x .githooks/pre-commit   # needed once after gonew export on POSIX
git config core.hooksPath .githooks
```

New projects initialize their own Git repository and configure their own hosting rules.

[MIT](LICENSE). Preserve the original copyright notice and add notices for your contributions.
