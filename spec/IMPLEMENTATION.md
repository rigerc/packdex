# packdex implementation plan

Builds what [SPEC.md](SPEC.md) defines. Section numbers like §5.3 refer to it. [PLAN.md](PLAN.md)
holds the reasoning. Each task is meant to be one reviewable pull request. Size: S, M, L, relative to
each other. Status was checked against the code and tests on 2026-12-29.

## 1. Foundations

**Go** 1.27.5 in `go.mod`. It fixes the five standard library vulnerabilities that `govulncheck`
reported with Go 1.27.3 on 2026-12-29.
Module path: `github.com/rigerc/packdex`.

### Libraries

What packdex itself uses, from `go.mod`:

| Need | Choice | Version | Note |
|---|---|---|---|
| CLI | `github.com/spf13/cobra` | 1.10.2 | `RunE`, `ExecuteContext`, built-in errors silenced |
| TOML | `github.com/pelletier/go-toml/v2` | 2.4.3 | Strict decoding. `internal/manifest` uses its `unstable` parser for comment-safe edits |
| Install lock file | `github.com/gofrs/flock` | 0.13.2 | |
| Parallel work | `golang.org/x/sync` | 0.25.0 | `errgroup`, `singleflight` |
| Windows errors, terminals | `golang.org/x/sys`, `golang.org/x/term` | 0.49.0, 0.40.0 | |
| CLI tests | `github.com/rogpeppe/go-internal` | 1.16.0 | `testscript`, tests only |
| Schema tests | `santhosh-tekuri/jsonschema/v6` + `dlclark/regexp2` | 6.0.3, 1.12.0 | Tests only. Go's own regex engine cannot compile the path patterns |
| Everything else | Standard library | | `net/http`, `encoding/json`, `archive/zip`, `os/exec` for Git |

packdex prompts with plain lines on stderr, so it needs no TUI library.

**Decision: the Modrinth, CurseForge, GitHub, ModDex, HTTP and download code is our own.** It is
written and tested, and the third-party libraries looked at are young or incomplete. Replacing it
would cost work and add dependencies without adding behaviour.

Considered and not adopted (findings from research on 2026-12-29, not rechecked since):

| Library | What it lacks, or why not |
|---|---|
| `codeberg.org/theepicblock/go-modrinth` | No `context`; `@latest` fails, so a commit must be pinned |
| `Rethunk-Tech/go-modrinth` | No release type, license or sides, which §5.1, §6.3 and side detection need |
| `Rethunk-Tech/go-curseforge` | No fingerprint match and no batch file request |
| `sjet47/go-curseforge` | No release since February 2025 |
| `Rethunk-Tech/go-httpkit`, `go-safefs` | One owner and no stars at the time of checking |
| `bartventer/httpcache` | Covers only the ETag cache that `internal/httpx` already has |
| `mclucy/lucy` | Alpha; its `go.mod` lists the whole application |
| `google/go-github`, `github/go-spdx` | Large for a few calls and one allow list |
| `meza/curseforge-fingerprint-go` | Returns 0 instead of an error when a file cannot be opened |
| `nothub/mrpack-install` | Rewrites `\` in paths, which §1.2 forbids, and logs directly |
| `packwiz/packwiz` | Global registries and Viper state. Reference for its format only |

Runtime validation is Go code with good messages. The JSON Schemas serve editors and tests, and
tests check that schema and Go validator agree on shared cases.

### Packages

```
cmd/packdex/                main: signals, terminal detection, exit
internal/cli/               commands, flags, prompts, text and JSON output, exit codes
internal/app/               one function per command and the Deps wiring; no printing
internal/model/             Key, RelPath, Side, Source, FileRef, Pairing, Error; no project imports
internal/userconfig/        the user's config.toml: load and edit
internal/secrets/           credentials in the system keyring
internal/manifest/          packdex.toml: read, validate, comment-safe edit
internal/lock/              packdex.lock: canonical read and write, validate, staleness
internal/httpx/             User-Agent, retry, Retry-After, rate limit, ETag cache, safe redirects
internal/platform/          Platform interface; modrinth/, curseforge/, github/
internal/catalog/           Catalog interface and auto (fallback); moddex/, direct/
internal/resolve/           choose version, dependencies, pairing; no network code
internal/loader/            loader registry and facts: names, version shape, file tags, version lines and order, ranges, server install; the version-list client
internal/jar/               mod IDs, sha1, sha512, fingerprint
internal/fetch/             parallel verified downloads, shared cache
internal/install/           plan, apply, transaction, state, local.toml, Git source
internal/pkgio/             importers and exporters
internal/license/           bundling decision
internal/site/              web page of a pack: projects, needs, themes, config files; no network code
internal/launcher/          Launcher interface, registry and helpers; prism/ (1.16); pandora/ and cmdlauncher/ (1.17-1.18)
internal/java/              Java version of a Minecraft version, and finding that Java
internal/game/              own client launcher: shared game files, loader client, offline player, start
internal/installer/         verified download and run of a loader installer
internal/crash/             crash reports and loader refusals: find, read, extract reasons
internal/server/            loader install, EULA, start and watch
```

Imports point downwards only: `cli` → `app` → the rest → `model`. No global state and no `init`
registration. Dependencies are passed in through `app.Deps` and `cli.Env`.

`scripts/paircheck` and `tests/live/` are tools beside the program: no package of the command imports
them.

### Core interfaces

```go
// platform: can supply a file that can be verified.
type Platform interface {
    Name() model.Source
    Project(ctx context.Context, ref string) (Project, error)
    Projects(ctx context.Context, ids []string) (map[string]Project, error)
    Search(ctx context.Context, q Query) ([]Project, error)
    Releases(ctx context.Context, projectID string, f Filter) ([]Release, error)
    Release(ctx context.Context, projectID, fileID string) (Release, error)
    ByHash(ctx context.Context, h []model.Hashes) (map[model.Hashes]Release, error)
    Open(ctx context.Context, f model.FileRef) (io.ReadCloser, error)
}

// catalog: finds and describes projects; never supplies downloads.
type Catalog interface {
    Name() string
    Search(ctx context.Context, q platform.Query) ([]Hit, error)
    Lookup(ctx context.Context, ref Ref) (Identity, error) // IDs on both platforms
    Counterparts(ctx context.Context, id Identity, on model.Source,
        f platform.Filter) (Candidates, error)
    Info(ctx context.Context, id Identity) (Info, error)
}

// Pure, so tested without a network.
func resolve.ChooseRelease(rs []platform.Release, rule Rule) (platform.Release, error)
func resolve.PairBySize(file model.FileRef, version string, published time.Time,
    cs catalog.Candidates, minecraft, loader string) (model.Pairing, *catalog.Candidate)
func install.PlanInstall(want Wanted, state State, disk Disk) []Action

// launcher: another program that owns the account and starts the game.
type Launcher interface {
    Name() model.LauncherName
    Instances(ctx context.Context) ([]Instance, error)
    Create(ctx context.Context, s Spec) (Instance, error)
    SetVersions(ctx context.Context, i Instance, s Spec) error
    Running(ctx context.Context, i Instance) (RunState, error) // yes, no or unknown
    Start(ctx context.Context, i Instance, j Join) error
}
```

GitHub implements only part of `Platform`; its other methods return `platform.ErrUnsupported`.

Errors: one `model.Error{Code, Message, Hint, Entries, Err}`. `cli` alone maps codes to exit
codes (§8).

### Quality gates

`make check` (`just check`) runs format check, vet, lint with anti-slop, race tests, an 80% coverage
minimum for each listed package, and a build. Add each new package to `COVERED_PACKAGES` in the
`Makefile`.

It passes since 2026-12-29, on Linux.

A new command or flag updates `README.md`, the docs and tests. A change to a file format updates
[SPEC.md](SPEC.md), its schema and the docs.

## 2. Tasks

Status: **done** means the "done when" test is met by code and tests here; **partly** means some of it
is missing, as noted below the table; **no** means not started.

Limits that apply to every "done":

- CurseForge has only been tested against recorded or hand-written responses. No API key was available.
- Windows and macOS builds were only vetted, not run. Tests ran on Linux.
- The CI workflows have not been reviewed, and this plan does not assume they have ever run.

### M0: Checks

| # | Task | Size | Status | Done when |
|---|---|---|---|---|
| 0.1 | Script: sample ~200 less popular NeoForge mods on both platforms, apply §5.3, compare with CurseForge sha1 | S | partly | Report shows correct, wrong, `pending` and `none` counts |
| 0.2 | Settle the license of the template code | S | no | Written permission or an upstream license, or that code replaced |
| 0.3 | Raise Go to 1.27.5 in `go.mod`, `AGENTS.md`, `README.md`, `INSTALL.md`, `CONTRIBUTING.md` and the docs | S | done | `govulncheck ./...` is clean and the checks pass |
| 0.4 | Close the gaps between code and spec found on 2026-12-29 | S | done | Each has a test |

**0.1:** [the script](../scripts/paircheck/main.go) and its tests exist. It has never run, because it
needs a CurseForge key. **Gate for 2.5 and 3.3:** any wrong match means tightening §5.3 and rerunning.
If wrong matches remain, keyless CurseForge export needs an explicit flag.

**0.2:** `imdevan/go-cli-template`, one of the two templates this repository started from, has no
upstream license, so its code cannot be relicensed as MIT. [LICENSE](../LICENSE) already claims MIT, so
MIT is unresolved. This blocks any public release, and it waits on someone else, so start early.
The other template, `go-agentic-template`, is BSD-2-Clause; keep its notice in `third_party/`.

No packdex Go package comes from the template: they were added afterwards, and `internal/app` replaced
a ten-line stub. The template demo is removed (1.0), but these files still derive from the templates
and need review:

- From `go-cli-template`, according to `MERGE_NOTES.md`: `justfile`, the docs site scaffolding in
  `docs/` (configuration, styles, assets, some page text), `.github/workflows/docs.yml` and
  `release.yml`, `assets/icon.svg`. Most were edited since; editing does not remove the origin.
- From `go-agentic-template` (BSD-2-Clause): `Makefile`, `ci.yml`, `.githooks/`, Dependabot and the
  lint setup.
- Origin not recorded: `.gitignore`, `.editorconfig`, `.golangci.yml`, `.custom-gcl.yml`.

**0.4** closed these: a `local.toml` that Git tracks is refused, and so are links at `run/` and `dist/`; `pin`
on `github`, `url` and `local` entries is an error; exports ask the catalog for a missing license;
`config.toml` is checked in full. Tests ran on Linux only.

### M1: Import and local install

| # | Task | Size | Needs | Status | Done when |
|---|---|---|---|---|---|
| 1.0 | Remove the template demo | S | | done | Checks pass; no `go-cli-template` left outside `third_party/` and history notes |
| 1.1 | CLI shell, `--version`, CI on Linux, macOS and Windows, lint | S | | partly | CI passes on all three |
| 1.2 | `model`: keys, paths, enums (§1) | S | 1.1 | done | Path cases pass; fuzzing finds no escape |
| 1.3 | `manifest`: strict read, validate, comment-safe `Set` and `Delete` (§2) | M | 1.2 | done | Editing changes only the intended bytes |
| 1.4 | `lock`: canonical write, validate, staleness (§3) | M | 1.2 | done | Read then write of the example gives identical bytes |
| 1.5 | `httpx` | M | 1.1 | done | Retry, `Retry-After`, ETag and credential-on-redirect tests pass |
| 1.6 | `modrinth` platform | M | 1.5 | done | Fixture tests; bulk hash lookup |
| 1.7 | `curseforge` platform, own key, manual downloads | M | 1.5 | done | Fixture tests; clear message without a key |
| 1.8 | `jar`: hashes, fingerprint, mod IDs including nested jars | M | 1.1 | done | Fingerprint matches known CurseForge values |
| 1.9 | `fetch`: cache keyed by sha512, limits, resume by retry | M | 1.5 | done | A corrupt or wrong-size file never enters the cache |
| 1.10 | Import `.mrpack` | M | 1.3, 1.4, 1.6, 1.8 | done | A real pack imports |
| 1.11 | Import CurseForge zip | M | 1.7, 1.10 | partly | A real pack imports |
| 1.12 | Import packwiz | M | 1.10 | partly | A real pack imports |
| 1.13 | `install` into a folder, state, transaction (§4.3) | L | 1.9 | done | Every row of the §4.3 table is tested; kill at each step recovers |
| 1.14 | `init`, `ls`, `capture`, `config set`, `--json`, exit codes | M | 1.13 | partly | One pack of each format imports and launches |
| 1.15 | `run server`, `--check`, `--accept-eula` (§4.5) | M | 1.13 | done | A real pack's server starts; a pack with a missing dependency exits 8; a wrong default Java is not used; `--yes` never accepts the EULA |
| 1.16 | `launcher list`, `link`, `create`; `play`; Prism (§4.4) | M | 1.13 | partly | A created instance launches the pack; a running or mismatched instance is refused |
| 1.17 | Pandora | S | 1.16 | done | Same tests, with a build that has `list` and one that does not |
| 1.18 | cmd-launcher | S | 1.16 | done | Same tests; game exit is reported |

`url` and `local` sources are read by 1.10 and installed by 1.13.

**Notes on partly done tasks:**

- 1.1: the commands, exit codes and `--json` are tested in `internal/cli/testdata/script/`. The CI
  workflow is an unreviewed draft. It runs tests on macOS and Windows but has not been seen to pass.
- 1.11 and 1.12: tested only with packs built by the tests. For 1.10, a real 80-mod Modrinth pack was
  imported and exported again by hand with matching hashes on 2026-12-29.
- 1.14: the commands work in tests. No imported pack has been launched in a game or launcher.
- 1.16 to 1.18: the adapters are covered by tests with fake launcher programs that record their
  arguments. Real Prism, Pandora and cmd-launcher runs were **skipped for now** at the maintainer's
  request, so no real created instance has started a pack yet. Test before publishing a release.

**Task 1.15.** Implemented config `java_paths` and `accept_eula` (§7.2), and exit codes 7 (EULA) and 8
(§8). Installing NeoForge 21.1.269 took about 21 s and 184 MB. Real test servers for Minecraft 1.21.1
and 1.20.1 started, reported ready and stopped cleanly with NeoForge. A server missing a mod dependency
exits 8 and reports the cause from its crash report. The default Java 17 was refused for 1.21.1; Java 21
was chosen through `java_paths`. Tests use a fake Java and a fake server. The real 1.20.1 run was by hand
and is not yet a nightly check.

**Task 1.16.** Implemented the launcher core, Prism adapter and the commands `launcher list`, `link`,
`create` and `play` (§4.4), the `[launcher]` table in `local.toml` (§7.1, still refused when Git tracks
the file), and `launchers.<name>.command` and `.dir` in `config.toml` (§7.2), with their schemas and
tests. The tests use fake launcher programs that record their arguments and check that credentials are
removed from the environment.

- *Prism:* options and file layout were read from its source; no instance was started. It has no command
  to ask whether an instance runs. Look for a Java process using the game folder; otherwise answer
  "unknown". If Prism is open it holds instance settings in memory, so change versions only while it is
  closed.

**Tasks 1.17 and 1.18.** Implemented the Pandora and cmd-launcher adapters on the 1.16 core; the
`[launcher]` local setting and `launchers.<name>` config settings accept their names. The tests use
fake launcher programs, including one that knows `list --json` and one that does not, and one whose
start command exits with a failure. Findings, checked on 2026-12-29 and not rechecked:
- *Pandora:* read from the user's fork's source and `--help`. `list --json`, `kill`, `--world`,
  `--server` and `--account` are on the fork's branch `feat/expand-cli-options`, not in upstream, which
  has only `--run-instance`. Without `list`, read `instances/*/info_v1.json`. `list --json` returns no
  path; the folder name is the instance name. Whether it can install NeoForge for 1.20.1 is unconfirmed.
- *cmd-launcher:* `instance create packtest -l neoforge -v 1.21.1 --loader-version 21.1.269` worked; no
  game was started. Use the program, not its Go packages: importing them creates `~/.minecraft` at
  startup, and signing in would need our own Microsoft app approval. Users sign in once with
  `cmd-launcher auth login`.

Test the launcher packages with fake launcher programs that record their arguments, so CI needs no
account. Test `internal/server` with a fake Java, and run one real `run server --check` nightly. Only do
so once a maintainer has accepted the EULA for that job.

### M2: Catalog and pairing

| # | Task | Size | Needs | Status | Done when |
|---|---|---|---|---|---|
| 2.1 | `direct` catalog | M | 1.6, 1.7 | done | Search and lookup work with no ModDex code present |
| 2.2 | ModDex client: lookup, batch, files, search, project, dependencies | M | 1.5 | done | Fixture tests for every error code used |
| 2.3 | `auto` fallback and outage breaker | M | 2.1, 2.2 | done | Same test suite passes with ModDex up, down, slow, limited and answering 404 |
| 2.4 | `search`, `info` with ModDex credit | S | 2.3 | done | Ratings show "Reviews from ModDex" and a link |
| 2.5 | Pairing by sha1, fingerprint and size; `pair` | L | 0.1, 1.8, 2.3 | partly | §5.3 table tests, including the MezzConfig case; never weakens a pairing |

2.5: the code and these tests exist. The gate from 0.1 is still open.

### M3: Exports

| # | Task | Size | Needs | Status | Done when |
|---|---|---|---|---|---|
| 3.1 | `license` decision (§6.3) | S | 1.4 | done | Every row tested |
| 3.2 | Export `.mrpack` | M | 3.1 | partly | Golden file; same input gives identical bytes; launches in Prism and the Modrinth App |
| 3.3 | Export CurseForge zip | M | 2.5, 3.1 | partly | Golden file; launches in the CurseForge App; 1.20.1 loader ID confirmed |
| 3.4 | Export server pack | S | 3.1 | partly | A server starts from it (check as in 1.15) |
| 3.5 | `export --check`, `--strict`, `bundled.md` | S | 3.2, 3.3 | done | Reports all problems at once, writes nothing |

3.2 to 3.4: golden files exist in `internal/pkgio/testdata/`. No export has been launched in any
launcher or server. The 1.20.1 CurseForge loader ID is unverified, and the export warns about it.

### M4: Editing

| # | Task | Size | Needs | Status | Done when |
|---|---|---|---|---|---|
| 4.1 | Version choice (§5.1) | M | 1.6 | done | Table tests, including 1.20.1 and `forge` tags |
| 4.2 | Dependency resolution across sources (§5.2) | L | 4.1, 2.5 | done | A CurseForge-only mod reuses a library installed from Modrinth |
| 4.3 | `add`, `rm`, orphan removal | M | 4.2, 1.3 | done | Failure leaves both files unchanged |
| 4.4 | `update`, `--check`, `pin` | M | 4.2 | done | Paired files move together or warn |
| 4.5 | GitHub source; `add` for URL and local files | M | 4.3 | partly | One of each installs and exports |
| 4.6 | `why`, `diff` | S | 4.3 | done | Markdown output usable as a changelog |

4.5: `add` is tested for each of the three sources and the export table covers them; no test installs
one of each. Downloads from GitHub are anonymous, so jars in a private repository's releases cannot be
downloaded.

### M5: Servers and release

| # | Task | Size | Needs | Status | Done when |
|---|---|---|---|---|---|
| 5.1 | `install <git-url>` with `--ref` | M | 1.13 | partly | Tag, branch, commit and private repo work |
| 5.2 | Server tests: update, interrupted update, edited config | M | 5.1 | partly | All pass on Linux and Windows |
| 5.3 | `audit` | M | 2.3 | done | Delisted, archived, incompatible, unpaired and disclosures reported |
| 5.4 | Completions, docs, published schemas, GoReleaser | M | all, 0.2 | partly | A new user can import and export from the docs alone |
| 5.5 | Read the ModDex and CurseForge terms, ask ModDex about the name | S | | no | Answers written down |
| 5.6 | `packdex repo`, the workspace template | M | 5.4 | done | SPEC §10; `repo` writes the template, refuses to overwrite, and CI validates packs with a pinned packdex |

- 5.1: tags, branches and commits are tested against local repositories. A private remote is untested.
- 5.2: the cases pass on Linux. They have not run on Windows.
- 5.4: Cobra's `completion` command and `scripts/completions.sh` exist; mod keys are not completed.
  Schemas are linked from the docs but not published with them. The docs, `.goreleaser.yaml` and the
  release workflow are unreviewed drafts.
- 5.5: nobody has read the terms. Do it early, because a bad answer could change the design.

**Releases.** Keep GoReleaser as drafted in [.goreleaser.yaml](../.goreleaser.yaml), with publishing
off: the release workflow only builds snapshot archives. Before publishing, settle 0.2 and add
third-party license notices.

`tests/live/`, `scripts/*.sh`, `scripts/covergate.awk`, the `Makefile`, the `justfile` and the CI
workflows are unreviewed drafts too.

## 3. Testing

- **Unit:** `resolve`, `license` and install planning are pure functions with table tests.
- **Schemas:** shared valid and invalid cases run through both the schema and the Go validator.
- **Commands:** `testscript` files run the command against a fake Modrinth.
- **API clients:** fake servers from `httptest`. No live network in normal CI.
- **Golden files:** all exports, byte for byte.
- **Fuzzing:** paths, manifest edits, archive imports. `make fuzz` runs all targets.
- **Crash tests:** stop `install` after each step, rerun, compare with a clean install.
- **Nightly:** a few live calls to each API (`tests/live`), to notice contract changes.
- **By hand, before release:** launch exports in Prism, the Modrinth App and the CurseForge App.

Normal CI should finish in minutes. Packages run in parallel, and fuzzing gets a short fixed budget
in CI with longer runs nightly.

## 4. Risks

| Risk | Handling |
|---|---|
| Size pairing picks the wrong file | M0 gate, §5.3 tie-breaks, `--strict`, sha1 when a key exists |
| CurseForge behaves differently from the recorded responses | Run `tests/live` and 0.1 as soon as a key exists |
| `go-toml` `unstable` API changes | Pinned version, one package, byte-level tests |
| A launcher changes its files or options | One package each; check `--help` and file versions, refuse what is unknown |
| Installing into a running game | Refuse when known, warn when unknown; keep the §4.3 transaction |
| Atomic replace differs on Windows, or a running server holds jars open | Transaction log, Windows CI, clear "stop the server first" error |
| The template's author does not grant a license | 0.2 early; the affected files are build and docs setup, which can be rewritten |
| ModDex terms or objection to the name | 5.5 early; `direct` catalog works alone |
| CurseForge terms on stored data and the HTTP cache | Lock keeps IDs and hashes, no CurseForge URLs; confirm in 5.5 |
| Unknown licenses are bundled by default | Warning, `bundled.md`, `--strict` |

## 5. Next

1. Review the drafts: docs, CI, `Makefile`, `justfile`, release config, scripts and live tests.
2. License (0.2). Send the request now; it waits on someone else.
3. Terms and the name (5.5).
4. Pairing check, once a CurseForge key exists (0.1).
5. Loader version checking and init picking the latest NeoForge: [PLAN-loader-version.md](PLAN-loader-version.md).
6. Checking dependencies between mods: [PLAN-dependencies.md](PLAN-dependencies.md) (done).
7. Web pages for packs, `packdex site`: [PLAN-site.md](PLAN-site.md) (done).
8. Fabric and Quilt packs: [PLAN-fabric-quilt.md](PLAN-fabric-quilt.md) (done).
9. Memory estimate for packs, `packdex memory`: [PLAN-memory.md](PLAN-memory.md) (built, constants not measured).
10. Default options for packs: [PLAN-default-options.md](PLAN-default-options.md) (built, launchers not tried).
11. A launcher of our own and a desktop app for several packs: [PLAN-desktop.md](PLAN-desktop.md) (agreed, in progress).
