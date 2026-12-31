# Contributing

## Setup

You need Go 1.27.5, GNU Make and, for the full checks, golangci-lint v2.15.0.
The pinned standalone anti-slop analyzer is built into a cache shared by your worktrees.
[Just](https://just.systems/) is optional.

```sh
git clone https://github.com/rigerc/packdex
cd packdex
make check
```

In [T3 Code](https://t3.codes), import the actions of `t3.json` once in Settings →
Projects → Actions. "Set up worktree" then prepares every new worktree;
elsewhere, run `sh scripts/worktree-setup.sh` yourself.

Read [AGENTS.md](AGENTS.md) for the rules and the layout, and
[spec/SPEC.md](spec/SPEC.md) for the file formats.

## Commands

```sh
just build          # bin/packdex, and updates the agent skill
just test           # fast tests
make check          # format, vet, lint, race tests, coverage, build, secrets, agent skill, desktop
make check-desktop  # desktop module: format, vet, lint, race tests, mygo vet, builds
make check-fast     # format, vet, tests only — fast feedback, NOT a substitute for make check
make skill          # update the agent skill
make fuzz           # every fuzz target, briefly; failing inputs are not minimized
go test -tags live ./tests/live   # read-only calls to the real services
```

`make check` knobs (defaults in the Makefile): `JOBS`, `TEST_PROCS`, `LINT_PROCS`,
`FUZZTIME`, `RACE_OPTIONS` (added to your `GORACE` for race runs; defaults to a
100ms exit grace period). Test results are cached and `GORACE` is not part of the
cache key, so set `GOFLAGS=-count=1` after changing either. Fake programs that tests start use 0ms while preserving
other race options (`internal/testenv`). `make race-selftest` verifies ordinary race detection remains
enabled; it does not guarantee detection of races first occurring during exit.

`make anti-slop-bin` populates the shared local cache explicitly; `make lint-go`
uses that standalone analyzer alongside stock golangci-lint. The analyzer version,
platform, Go toolchain and cgo mode are part of its cache key.

Tests must not use the network, except the live tests.

## Secrets

Run `just hooks-install` once per clone. The pre-commit hook then refuses a
commit that holds a credential, and checks format, lint and the agent skill.
`make check` and CI scan the history of the branch; the rules are in
`.gitleaks.toml`. CI's quality job sets `CHECK_SECRETS=0` because a dedicated
secrets job already runs the full-history scan and selftest.

If a key does get committed, replace it at the service first. Taking it out of
the history does not make it secret again.

## Agent skill

`skills/packdex` teaches coding agents to use packdex. It is generated from the
`--help` text with
[cobra-to-skills](https://github.com/yardenshoham/cobra-to-skills), so do not
edit it. After changing a command or flag, run `make skill` (or `just build`)
and commit the result; `go build` does not update it. `make check` and CI fail
when it is outdated. The notes and description are in `scripts/skill.sh`.

## Size pairing check

`scripts/paircheck` samples less popular mods and measures how often size
pairing picks the right CurseForge file. It calls the real services and needs
your own `CURSEFORGE_API_KEY`:

```sh
go run ./scripts/paircheck -n 200
```

## Releases

`goreleaser release --snapshot --clean` builds the archives into `dist/`. A
`v*` tag runs the same in CI. Nothing is published automatically.

## Documentation site

The pages are in `docs/src/content/docs` and are written by hand.
`just docs-dev` serves them and `just docs-build` builds them with Astro
(needs [Bun](https://bun.sh/)). No documentation pages are
generated from the code, so update them when a command or flag changes.

## Submitting changes

1. Fork the repository and create a branch from `main`.
2. Make your change with tests, and run `make check`.
3. Open a pull request that says what changed and why.
