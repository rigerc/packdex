# Merge notes

## Source archives

- `go-cli-template-main.zip`: base application, commands, UI, TOML config,
  docs, packaging and release pipelines, Go modules and tests.
- `go-agentic-template-main.zip`: environment configuration, structured
  logging, testable example business logic, strict quality and CI tools.

## Integration choices

1. **One executable:** keep `cmd/go-cli-template` and expose the agentic
   application's greeting via `go-cli-template greet [name]`. The small
   `cmd/app` binary was not retained separately because it would duplicate
   the purpose of the existing CLI entrypoint.
2. **Keep both configuration models:** the existing TOML loader remains
   `internal/config`; the agentic environment loader is now
   `internal/runtimeconfig` to avoid incompatible `Config` definitions.
3. **Independent example logic:** the agentic sample app now lives under
   `internal/greeting` and is invoked with an injected logger from the command.
4. **Preserve existing CLI ecosystem:** existing docs, just recipes, UI,
   packaging and GitHub release/docs workflows are retained. Agentic CI,
   Git hooks, Dependabot, and additional quality recipes were added.
5. **Right-size quality checks:** the 80% coverage gate applies to the three
   newly imported runtime packages; plugin-based lint, gofmt, vet, race
   testing and building cover the full repository. Lint applies to every
   package, while the coverage gate avoids an unrelated legacy CLI coverage
   deficit.
6. **Pin Go toolchain:** `go.mod` and release builds use Go 1.26.10 to align
   with the agentic quality-toolchain setup.

## Post-merge updates

1. **Charm stack v2:** Bubble Tea, Bubbles, Lip Gloss and Huh now use the
   `charm.land/.../v2` modules pinned by the `charmed-*` skills. The root
   model returns `tea.View`, key handling uses `tea.KeyPressMsg`, textarea and
   list styles use the v2 style accessors, Huh themes are `ThemeFunc` values,
   and `ConfirmationModel` exposes `Render()` for embedding plus `View()` for
   standalone use.
2. **Lint green across the repository:** the custom linter was raised to
   golangci-lint v2.15.0 with anti-slop v1.4.1 so it can type-check the current
   Go toolchain, and all remaining findings (package docs, error flow, gosec
   permissions, staticcheck simplifications, unused code, editor argument
   appends) were fixed. Both menus, CI and the Makefile now lint `./...`.
3. **Validation:** `make check` passes — gofmt, `go vet`, custom lint,
   `go test -race ./...`, 100% runtime-package coverage and build — and the
   built CLI was smoke-tested with `--version`, `--help` and `greet`.

## License

Agentic source adapted here is distributed with the upstream BSD-2-Clause
license in `third_party/go-agentic-template/LICENSE`. This file applies to
that material, not as a new license declaration for the preexisting CLI.
