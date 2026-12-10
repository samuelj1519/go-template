# Agent instructions

This repository maintains a single-source-of-truth Go project template under `template/` plus its contract test suite under `tools/template-tests/`.

- Before editing, check the working directory, Git branch, existing uncommitted changes, and task scope. Read `CONTRIBUTING.md` for workflow details.
- Edit template files directly under `template/` (there is no root mirror).
- Before finishing, verify both the template and contract tests:
  - `go -C template run ./tools/check`
  - `go -C tools/template-tests vet ./...`
  - `go -C tools/template-tests run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run --config ../../template/.golangci.yml`
  - `go -C tools/template-tests test -count=1 ./...`
- For changes to template guardrails, structure, or generation contracts, run a fresh-context read-only review on the final diff.
- Confirm with the user before committing, pushing, tagging, or changing license/dependency terms.
