# Go project template

A lightweight, MIT-licensed Go CLI project template designed for `gonew`, modern Go engineering practices, and AI/Harness workflows.

## Create a project

Requires Go 1.27.5. Run from the parent directory where you want to create your new project:

```sh
go run golang.org/x/tools/cmd/gonew@v0.52.0 github.com/samuelj1519/go-template/template@v1.0.0 github.com/acme/orders ./orders
```

Replace `github.com/acme/orders` with your module path and `./orders` with your target directory. Use `@main` instead of `@v1.0.0` to track the latest unreleased template.

## What's inside `template/`

- `cmd/app` — testable CLI entry (`run(ctx, args, stdout)`), `--version` via `runtime/debug.ReadBuildInfo`, and unit tests.
- `internal/text` — transport-independent example package with table-driven and fuzz tests.
- `tools/check` — lightweight daily check runner (`gofmt`, `go vet ./...`, `golangci-lint run`, `go test -race ./...`), `fmt`, `pre-commit`, and on-demand `vuln`.
- `.golangci.yml` — curated, low-noise linter config with scoped production/test rules.
- `.githooks/pre-commit` — fast local hook checking staged changes via `tools/check pre-commit` (`gofmt` + `go vet ./...`, no tool downloads).
- `AGENTS.md` & `docs/` — concise, progressive-disclosure guidance for humans and coding agents.

See [CONTRIBUTING.md](CONTRIBUTING.md) for maintaining and testing the template repository.

[MIT](LICENSE).
