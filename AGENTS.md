# Contributor / coding-agent instructions

## Purpose and boundaries

This is a Cobra/Bubble Tea CLI with a layered architecture plus the validated
runtime configuration, structured logging, and focused quality tooling adapted
from the Go agentic starter. The agentic starter does **not** provide an LLM
agent framework; do not introduce one without an explicit requirement.

## Environment

- Use Go **1.26.10** from `go.mod`, Just, and GNU Make for quality checks.
- `just build` and `just test` run fast CLI development tasks.
- Run `just check` / `make check` before submitting changes: gofmt check,
  `go vet ./...`, pinned custom golangci-lint / anti-slop on all packages,
  race tests across the repository, 80% runtime package coverage, and build.
- `just lint` builds `custom-gcl` via golangci-lint v2.15.0 as needed.
  A plain `golangci-lint run` does **not** load the anti-slop module plugin.
- `just audit` requires `govulncheck` and checks module vulnerabilities.
- Never commit `.env`, local secrets, coverage reports, or binaries.

## Structure

- `cmd/go-cli-template/`: executable, Cobra commands and interactive root.
- `internal/app/`, `internal/workflow/`, `internal/domain/`: existing CLI
  composition and business-layer extension points.
- `internal/config/`: TOML file configuration manager for CLI presentation.
- `internal/runtimeconfig/`: validated `APP_ENV`/`LOG_LEVEL` with injected lookup.
- `internal/logging/`: injectable `slog` logger factory.
- `internal/greeting/`: testable business example used by `greet` command.
- `internal/ui/`: inline Bubble Tea/Bubbles/Lip Gloss components.
- `internal/adapters/`: external system boundaries; `internal/utils/`: helpers.
- `internal/package/package.toml`: source of project metadata; run `just sync`
  after editing it and inspect the resulting diff.
- `sample.env`: runtime environment example; update it along with validation.

## Code style

Use `gofmt`; keep I/O at boundaries, inject loggers/writers/lookups, prefer
explicit errors to panics, and add tests for invalid settings and failure
paths. Avoid global mutable state in new code. Keep interactive UI inline,
not full-screen, and use existing UI packages rather than adding a framework.
When new commands/flags are added, update `README.md`, docs and relevant tests.
When new TOML settings are added, update `example-config.toml` and
`cmd/go-cli-template/config_init.go`.

## Changes and security

Keep changes task-scoped and review dependencies. Do not bypass failing checks
or introduce publishing/deployment automation without a specific requirement.
`just sync` and publishing recipes can modify multiple files; review changes.
