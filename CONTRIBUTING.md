# Maintaining the Go template

`template/` is the single source of truth for the distributed Go module `github.com/samuelj1519/go-template/template`. Repository root holds only maintainer files (`README.md`, `AGENTS.md`, `CONTRIBUTING.md`, `tools/template-tests/`, and `.github/workflows/template.yml`).

## Create a project

Install Go, then run one command from the directory that will contain the new project:

```sh
go run golang.org/x/tools/cmd/gonew@v0.52.0 github.com/samuelj1519/go-template/template@v1.0.1 github.com/acme/orders ./orders
```

Go downloads, builds, and caches the pinned `gonew` tool and the template. Hyphenated module paths and major-version suffixes such as `example.com/team/orders/v2` are supported; pass the directory explicitly to keep its name independent of that suffix. For a nested-module release `v1.0.1`, use repository tag `template/v1.0.1`.

## Test an unpublished local template

Prepare the local module proxy and install the pinned `gonew` tool once:

```sh
go -C tools/template-tests run . pack
GOBIN="$PWD/artifacts/bin" go install golang.org/x/tools/cmd/gonew@v0.52.0
```

Create a project strictly against the local proxy (POSIX shell):

```sh
GOTOOLCHAIN="$(go -C template env GOVERSION)" GOPROXY="file://$PWD/artifacts/proxy,off" GONOPROXY=none GONOSUMDB=github.com/samuelj1519/go-template/template ./artifacts/bin/gonew github.com/samuelj1519/go-template/template@latest example.com/my-app ../my-app
```

On PowerShell, scope the temporary environment variables so subsequent commands keep normal proxy settings:

```powershell
$saved = @{}
foreach ($name in 'GOBIN', 'GOTOOLCHAIN', 'GOPROXY', 'GONOPROXY', 'GONOSUMDB') {
  $saved[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
}
try {
  $env:GOBIN = Join-Path $PWD 'artifacts/bin'
  go install golang.org/x/tools/cmd/gonew@v0.52.0
  $env:GOTOOLCHAIN = (go -C template env GOVERSION).Trim()
  $env:GOPROXY = ([Uri](Join-Path $PWD 'artifacts/proxy')).AbsoluteUri + ',off'
  $env:GONOPROXY = 'none'
  $env:GONOSUMDB = 'github.com/samuelj1519/go-template/template'
  ./artifacts/bin/gonew.exe github.com/samuelj1519/go-template/template@latest example.com/my-app ../my-app
} finally {
  foreach ($entry in $saved.GetEnumerator()) {
    [Environment]::SetEnvironmentVariable($entry.Key, $entry.Value, 'Process')
  }
}
```

## Verify maintenance

```sh
go -C template run ./tools/check
go -C tools/template-tests vet ./...
go -C tools/template-tests run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run --config ../../template/.golangci.yml
go -C tools/template-tests test -count=1 ./...
```

Run `go -C template run ./tools/check vuln` on demand or before releases.

## Local artifacts

`artifacts/` is ignored by Git and excluded from generation inputs. Maintainer packing writes local proxy fixtures under `artifacts/proxy/`.
