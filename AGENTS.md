# Contributor / coding-agent instructions

## Purpose and boundaries

packdex builds and maintains NeoForge modpacks for Modrinth and CurseForge. It is
a Cobra CLI (`cmd/packdex`) with a layered architecture. The file formats and
behaviour are defined in `spec/SPEC.md`, which is the authority;
`spec/IMPLEMENTATION.md` has the package plan.

The repository began as a CLI template. Its demo binary `cmd/go-cli-template`
stays and must keep compiling, but it is not part of packdex. The template also
carried quality tooling adapted from the Go agentic starter. That starter does
**not** provide an LLM agent framework; do not introduce one without an explicit
requirement.

## Environment

- Use Go **1.26.10** from `go.mod`, Just, and GNU Make for quality checks.
- `just build` (writes `bin/packdex`) and `just test` run fast development tasks.
- Run `just check` / `make check` before submitting changes: gofmt check,
  `go vet ./...`, pinned custom golangci-lint / anti-slop on all packages,
  race tests across the repository, 80% coverage for each gated package, and
  the `dist/packdex` build. The parts run in parallel (`JOBS`, default 3).
- A new package under `internal/` for packdex goes in `COVERED_PACKAGES` in the
  Makefile.
- `just lint` builds `custom-gcl` via golangci-lint v2.15.0 as needed.
  A plain `golangci-lint run` does **not** load the anti-slop module plugin.
- `just fuzz` runs every fuzz target briefly.
- `just audit` requires `govulncheck` and checks module vulnerabilities.
- Live tests (`go test -tags live ./tests/live`) call the real services with
  read-only requests. Normal tests must not use the network.
- Never commit `.env`, local secrets, coverage reports, or binaries.

## Structure

- `cmd/packdex/`: the product's entry point: signals, exit code, version.
- `internal/cli/`: commands, flags, prompts, text and JSON output.
- `internal/app/`: one function per command; no printing, no `os.Exit`.
- `internal/model/`: shared types; imports nothing else from the project.
- `internal/manifest/`, `internal/lock/`: `packdex.toml` and `packdex.lock`.
- `internal/platform/` (`modrinth`, `curseforge`, `github`): file sources.
- `internal/catalog/` (`moddex`, `direct`): finds and describes projects.
- `internal/resolve/`: version choice, dependencies, pairing; no network code.
- `internal/httpx/`, `internal/fetch/`, `internal/jar/`: HTTP, verified
  downloads, jar metadata and hashes.
- `internal/install/`: install plan, transaction, state, Git sources.
- `internal/pkgio/`, `internal/license/`: importers, exporters, bundling rules.
- `internal/userconfig/`: the user's `config.toml`.
- `spec/`: format specification, JSON Schemas and examples.
- `scripts/`: coverage gate, fuzzing, completions, `paircheck`.
- `tests/live/`: live contract tests behind the `live` build tag.
- Imports point downwards: `cli` → `app` → the other packages → `model`.
- Template demo only: `cmd/go-cli-template/`, `internal/workflow/`,
  `internal/domain/`, `internal/config/`, `internal/runtimeconfig/`,
  `internal/logging/`, `internal/greeting/`, `internal/ui/`,
  `internal/adapters/`, `internal/utils/`.
- `internal/package/package.toml`: source of the template's project metadata; run
  `just sync` after editing it and inspect the resulting diff.
- `sample.env`: runtime environment example; update it along with validation.

## Code style

Use `gofmt`; keep I/O at boundaries, inject loggers/writers/lookups, prefer
explicit errors to panics, and add tests for invalid settings and failure
paths. Avoid global mutable state in new code. Keep interactive UI inline,
not full-screen, and use existing UI packages rather than adding a framework.
When new commands/flags are added, update `README.md`, docs and relevant tests.
When new TOML settings are added to the template demo, update
`example-config.toml` and `cmd/go-cli-template/config_init.go`. When packdex
file formats change, update `spec/`, the schemas and `docs/`.
packdex has no global state and no `init` registration; errors are `*model.Error`
with a code and a hint. Credentials must never reach files, logs or errors.

## Changes and security

Keep changes task-scoped and review dependencies. Do not bypass failing checks
or introduce publishing/deployment automation without a specific requirement.
The release workflow only builds archives.
`just sync` and publishing recipes can modify multiple files; review changes.
