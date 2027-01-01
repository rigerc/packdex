# Contributor / coding-agent instructions

## Purpose and boundaries

packdex builds and maintains NeoForge, Fabric and Quilt modpacks for Modrinth and CurseForge. It is
a Cobra CLI (`cmd/packdex`) with a layered architecture. The file formats and
behaviour are defined in `spec/SPEC.md`, which is the authority;
`spec/IMPLEMENTATION.md` has the package plan and the task list.

Prompts and progress are plain lines on stderr, and stdout carries the result
(one JSON object with `--json`). Prompts may use `charm.land/huh/v2` when stdin
is a real terminal (internal/cli/prompt.go, prompt_huh.go); huh is for prompts
only. Do not add another TUI framework, or an LLM agent framework, without an
explicit requirement.

## Environment

- Use Go **1.27.5** from `go.mod`, Just, and GNU Make for quality checks.
- `just build` (writes `bin/packdex` and updates `skills/packdex/`) and
  `just test` run fast development tasks.
- While iterating, run `just check-fast` / `make check-fast`: gofmt check,
  `go vet ./...` and `go test ./...`. It skips lint, race tests, the coverage
  gate, the secret scan, the skill check, the desktop module and the build, so
  it never replaces `make check`.
- Run `just check` / `make check` once, when the work is finished and before
  committing or submitting changes, not after every edit: gofmt check,
  `go vet ./...`, pinned golangci-lint v2.15.0 plus anti-slop-go on all packages,
  race tests across the repository, 80% coverage for each gated package, the
  secret scan, the agent skill check, and the `dist/packdex` build. The parts run in parallel (`JOBS`, default 3).
- The desktop app in `desktop/` is its own Go module with MyGo 1.0 pinned
  (`go tool mygo`). `make check-desktop` runs its format, vet, lint, race
  tests, `mygo vet` and host and cross builds; it is part of `make check`.
  GTK 4.6 or later on Linux is needed only to run the window: builds need no
  cgo.
- To see or try the desktop app, use `scripts/ui-harness.sh`: it runs the real
  view on a fake engine, without a display, network or the user's packs. The
  `desktop-ui-testing` skill says how. Every screen and dialog of the app is in
  `scenes()` in `desktop/internal/view/layout_test.go`; add new ones there.
- A new package under `internal/` goes in `COVERED_PACKAGES` in the Makefile.
- `make lint-go` runs stock golangci-lint and the pinned standalone anti-slop-go
  analyzer. `make anti-slop-bin` builds it once into a Go-user cache shared by
  worktrees. CI caches that binary too.
- `skills/packdex/` is generated from the `--help` text; do not edit it. Run
  `just skill` (or `make skill`) after changing a command or flag and commit the
  result. Its notes and description are in `scripts/skill.sh`.
- The pre-commit hook (`.githooks/pre-commit`, enabled by `just hooks-install`)
  runs `make skill` and stages `skills/packdex/`, so the skill is regenerated
  on every commit. Run `just skill` yourself only to see the result earlier. Do
  not skip the hook with `--no-verify`.
- `assets/icon.svg` is the logo. After changing it, run `just icon` and commit
  the copies it makes in `desktop/internal/brand/` and `docs/public/`; a test
  fails when they are old.
- `just fuzz` runs every fuzz target briefly.
- `just audit` requires `govulncheck` and checks module vulnerabilities.
- Live tests (`go test -tags live ./tests/live`) call the real services with
  read-only requests. Normal tests must not use the network.
- `just hooks-install` enables the pre-commit hook. `make secrets` (part of
  `make check`) scans the branch history for credentials using `.gitleaks.toml`.
- `t3.json` has the T3 Code actions. `scripts/worktree-setup.sh` runs in each new
  worktree: it enables the hook and gets the Go and docs dependencies. Update the
  third-party skills (`.agents/skills/`, `skills-lock.json`) with the "Update
  skills" action, in a change of its own.
- Never commit `.env`, local secrets, coverage reports, or binaries.

## Structure

- `desktop/`: the desktop app, a separate Go module on MyGo 1.0 (pinned);
  `main.go` starts the window, `mygo.json` has its name, identifier and icon.
  `internal/brand/` has the icon, made from `assets/icon.svg`.
  `internal/fixture/` has named states of the app for tests and for
  `cmd/packdex-harness`, the app on a fake engine for agents to drive.
- `cmd/packdex/`: entry point: signals, terminal detection, exit code, version.
- `internal/cli/`: commands, flags, prompts, text and JSON output, exit codes.
- `internal/app/`: one function per command; no printing, no `os.Exit`.
- `internal/model/`: shared types; imports nothing else from the project.
- `internal/manifest/`, `internal/lock/`: `packdex.toml` and `packdex.lock`.
- `internal/platform/` (`modrinth`, `curseforge`, `github`): file sources.
- `internal/catalog/` (`moddex`, `direct`): finds and describes projects.
- `internal/resolve/`: version choice, dependencies, pairing; no network code.
- `internal/httpx/`, `internal/fetch/`, `internal/jar/`: HTTP, verified
  downloads, jar metadata and hashes.
- `internal/install/`: install plan, transaction, state, `local.toml`, Git
  sources.
- `internal/gameopts/`: combines `options.txt` files; no I/O.
- `internal/pkgio/`, `internal/license/`: importers, exporters, bundling rules.
- `internal/site/`: the web page of a pack; no network code. `assets/` has its
  template, styles, script and font.
- `internal/userconfig/`: the user's `config.toml`.
- `internal/secrets/`: credentials in the system keyring.
- `internal/launcher/`: launcher adapters (`prism`, `pandora`, `cmdlauncher`)
  and the logic behind `launcher` and `play`.
- `internal/java/`: the Java version Mojang names for Minecraft, and finding it.
- `internal/game/`: packdex's own launcher: the shared game files, NeoForge's
  client and starting the game offline.
- `internal/installer/`: verified download and run of a loader's installer.
- `internal/crash/`: crash reports and loader refusals, and their reasons.
- `internal/server/`: `run server` support: loader install, EULA, start and
  readiness.
- `internal/memory/`, `internal/sysmem/`: the memory estimate of a pack, and the
  memory of this computer.
- `internal/testenv/`: environment of the fake programs that tests start.
- `scripts/`: coverage gate, fuzzing, completions, agent skill, worktree
  setup, desktop UI harness, `paircheck`.
- `skills/packdex/`: generated agent skill for packdex users. `skills/embed.go`
  embeds it, and `packdex repo` writes it into a workspace.
- `tests/live/`: live contract tests behind the `live` build tag.
- `docs/`: the documentation site (Astro); pages are written by hand.

Imports point downwards: `cli` → `app` → the other packages → `model`.

## Settings and schemas

- `config.toml`, per user: `internal/userconfig/`. It holds no credentials.
- Credentials: the system keyring (`internal/secrets/`). The variables in
  `sample.env` win over it; update that file when one changes. Tests use
  `secrets.Memory`, never the real keyring.
- `packdex.toml`, `packdex.lock`: `internal/manifest/`, `internal/lock/`.
- `.packdex/local.toml` and install state: `internal/install/`.
- `spec/schemas/`: JSON Schemas for these files; `spec/examples/`: examples.
  The Go validators are what run; tests check that they agree with the schemas.

## Code style

Use `gofmt`; keep I/O at boundaries, pass dependencies in (`app.Deps`,
`cli.Env`), prefer explicit errors to panics, and add tests for invalid input and
failure paths. No global mutable state and no `init` registration. Errors are
`*model.Error` with a code and a hint. Credentials must never reach logs, errors
or any file.

When commands or flags change, update `README.md`, `docs/`, tests and the agent
skill (`just skill`). When a file format or setting changes, update `spec/SPEC.md`, its schema and `docs/`.

## Changes and security

Keep changes task-scoped and review dependencies. Do not bypass failing checks
or introduce publishing/deployment automation without a specific requirement.
The release workflow only builds snapshot archives (`.goreleaser.yaml` has
publishing off).

## Beads and T3 Code

Beads issues are not GitHub issues. Do not attempt to link Beads issues using T3 Code.

<!-- BEGIN BEADS INTEGRATION v:1 profile:minimal hash:6ffdf896 -->
## Beads Issue Tracker

This project uses **bd (beads)** for issue tracking. Run `bd prime` to see full workflow context and commands.

### Quick Reference

```bash
bd ready              # Find available work
bd show <id>          # View issue details
bd update <id> --claim  # Claim work
bd close <id>         # Complete work
```

### Rules

- Use `bd` for ALL task tracking — do NOT use TodoWrite, TaskCreate, or markdown TODO lists
- Run `bd prime` for detailed command reference and session close protocol
- Use `bd remember` for durable project facts — not per-tool memory files, which fragment across accounts; keep per-operator preferences in your harness's own memory

**Architecture in one line:** issues live in a local Dolt DB; sync uses `refs/dolt/data` on your git remote; `.beads/issues.jsonl` is a passive export. See https://github.com/gastownhall/beads/blob/main/docs/core-concepts/sync-concepts.md for details and anti-patterns.

## Agent Context Profiles

The managed Beads block is task-tracking guidance, not permission to override repository, user, or orchestrator instructions.

- **Conservative (default)**: Use `bd` for task tracking. Do not run git commits, git pushes, or Dolt remote sync unless explicitly asked. At handoff, report changed files, validation, and suggested next commands.
- **Minimal**: Keep tool instruction files as pointers to `bd prime`; use the same conservative git policy unless active instructions say otherwise.
- **Team-maintainer**: Only when the repository explicitly opts in, agents may close beads, run quality gates, commit, and push as part of session close. A current "do not commit" or "do not push" instruction still wins.

## Session Completion

This protocol applies when ending a Beads implementation workflow. It is subordinate to explicit user, repository, and orchestrator instructions.

1. **File issues for remaining work** - Create beads for anything that needs follow-up
2. **Run quality gates** (if code changed) - Tests, linters, builds
3. **Update issue status** - Close finished work, update in-progress items
4. **Handle git/sync by active profile**:
   ```bash
   # Conservative/minimal/default: report status and proposed commands; wait for approval.
   git status

   # Team-maintainer opt-in only, unless current instructions forbid it:
   git pull --rebase
   bd dolt push
   git push
   git status
   ```
5. **Hand off** - Summarize changes, validation, issue status, and any blocked sync/commit/push step

**Critical rules:**
- Explicit user or orchestrator instructions override this Beads block.
- Do not commit or push without clear authority from the active profile or the current user request.
- If a required sync or push is blocked, stop and report the exact command and error.
<!-- END BEADS INTEGRATION -->

<!-- BEGIN BEADS CODEX SETUP: generated by bd setup codex -->
## Beads Issue Tracker

Use Beads (`bd`) for durable task tracking in repositories that include it. Use the `beads` skill at `.agents/skills/beads/SKILL.md` (project install) or `~/.agents/skills/beads/SKILL.md` (global install) for Beads workflow guidance, then use the `bd` CLI for issue operations.

### Quick Reference

```bash
bd ready                # Find available work
bd show <id>            # View issue details
bd update <id> --claim  # Claim work
bd close <id>           # Complete work
bd prime                # Refresh Beads context
```

### Rules

- Use `bd` for all task tracking; do not create markdown TODO lists.
- Run `bd prime` when Beads context is missing or stale. Codex 0.129.0+ can load Beads context automatically through native hooks; use `/hooks` to inspect or toggle them.
- Keep durable project facts in Beads via `bd remember` rather than in per-tool memory files, which fragment across accounts; per-operator preferences belong in your harness's own memory.

**Architecture in one line:** issues live in a local Dolt DB; sync uses `refs/dolt/data` on your git remote; `.beads/issues.jsonl` is a passive export. See https://github.com/gastownhall/beads/blob/main/docs/core-concepts/sync-concepts.md for details and anti-patterns.
<!-- END BEADS CODEX SETUP -->
