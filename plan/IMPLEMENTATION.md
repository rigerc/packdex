# packdex implementation plan

Builds what [SPEC.md](SPEC.md) defines, on the Cobra/Bubble Tea template already in this repository.
Section numbers like §5.3 refer to the spec. Each task is meant to be one reviewable pull request.
Size: S, M, L, relative to each other.

## 1. Foundations

**Go** 1.27.5, raised from 1.26.10 because several libraries below need it. Module path:
`github.com/rigerc/packdex`.

**Rule:** use a library when it is maintained (activity in 2026) and covers the need. Write code only
for the gaps. Checked on 2026-12-29.

| Need | Library | Version | Note |
|---|---|---|---|
| CLI, prompts, logs | Cobra, `internal/ui`, `log/slog` | in template | `RunE`, `ExecuteContext`; prompts inline only; logs to stderr |
| Modrinth API | `codeberg.org/theepicblock/go-modrinth` | commit `013263817bbf` | packwiz's fork. Has release type, license, sides and the new `environment` field. Pin the commit: `@latest` fails |
| CurseForge API | `Rethunk-Tech/go-curseforge` | 0.4.2 | Search, mods, files, download URL, distribution flag. Lacks fingerprint match and batch files |
| HTTP rules, downloads | `Rethunk-Tech/go-httpkit` | 0.3.4 | Typed 404 and 429 with `Retry-After`, safe redirects, body limits; `download` resumes and checks sha512 |
| File safety | `Rethunk-Tech/go-safefs` | 0.10.1 | Atomic writes, "in use by another program", path-in-root checks |
| ETag cache | `bartventer/httpcache` | 0.14.0 | A `RoundTripper`; revalidates with ETags |
| Rate limits, parallelism | `golang.org/x/time/rate`, `x/sync/errgroup` | 0.16.0, 0.25.0 | |
| Mod IDs and fingerprint | `mclucy/lucy/artifact` | 0.0.1-alpha.11 | `ReadModules` and `MurmurHashBytes`. Alpha, so expect API changes |
| License identifiers | `github/go-spdx/v2` | 2.8.0 | Validates and evaluates SPDX expressions; the allowed list is ours |
| GitHub releases | `google/go-github/v94` | 94.0.0 | |
| Install lock file | `gofrs/flock` | 0.13.2 | |
| TOML | `pelletier/go-toml/v2` | 2.4.3 | Up from 2.2.4, whose `unstable` parser reports an empty range for key-value lines. Keep the unstable API inside `internal/tomledit` |
| Schema tests | `santhosh-tekuri/jsonschema/v6` + `dlclark/regexp2` | 6.0.3, 1.12.0 | Tests only. Go's own regex engine cannot compile the path patterns |
| Zip, sha1, sha512, Git | Standard library | | `archive/zip`, `crypto`, `os/exec` |

Tested together on a renamed copy of this repository: lint, race tests, `govulncheck`, and Linux, macOS
and Windows builds all pass. A live trial listed JEI versions, downloaded and verified the jar, looked it
up by hash and read its mod ID. Fingerprints matched two known CurseForge values. No call was made with a
CurseForge key.

**Written by us, because nothing suitable is maintained:**

- The ModDex client. No Go client was found.
- Two CurseForge calls, `POST /v1/fingerprints` and `POST /v1/mods/files`, through `httpkit.DoJSON`.
  Offer them to `go-curseforge`.
- `.mrpack`, CurseForge zip and packwiz formats: small structs over `archive/zip` and `go-toml`.
- Minecraft and NeoForge version lists: one JSON request each, to `piston-meta.mojang.com` and
  `maven.neoforged.net`.

**Looked at and not used:**

| Library | Why |
|---|---|
| `Rethunk-Tech/go-modrinth` | No release type, license or sides, which §5.1, §6.3 and side detection need |
| `sjet47/go-curseforge` | Has the missing calls, but no release since February 2025 |
| `meza/curseforge-fingerprint-go` | Returns 0 instead of an error when a file cannot be opened |
| `nothub/mrpack-install` | Silently rewrites `\` in paths, which §1.2 forbids, and logs directly. Good reference |
| `packwiz/packwiz` | Global registries and Viper state. Reference for its format |

**Rules for these dependencies**

- Each API library is imported by one adapter only, and its types never leave it, so it can be replaced.
- The Modrinth fork takes no `context`. The adapter builds a client per call whose `RoundTripper` applies
  the context and turns error answers into `httpkit.StatusError`. Tested: cancelling and 404 both work.
- Most are young or have few users; the three Rethunk ones have one owner and no stars yet. Pin exact
  versions and read the diff on each update. All licenses are MIT, BSD or Apache-2.0, so they can be forked.
- `lucy` lists its whole application in `go.mod`, which raises Bubble Tea to 2.2.0, Lip Gloss to 2.1.1 and
  pflag to 1.1.0. Only its parser, `go-toml` and a YAML package are compiled in.
- Do not write CurseForge or credentialed answers to the disk cache until 5.5 settles the terms.

Runtime validation is Go code with good messages. The JSON Schemas serve editors and tests, and a
test proves both agree on the same cases.

### Packages

Kept from the template unless marked **new**.

```
cmd/packdex/                main, signals, exit codes, one file per command, text and JSON output
internal/app/               builds Deps: config, credentials, logger, clients
internal/workflow/          one function per command; no printing, no os.Exit
internal/domain/            Key, RelPath, Side, Source, FileRef, Pairing, and the existing Config
internal/errors/            Error{Code, Message, Hint, Entries, Err}
internal/config/            user config.toml
internal/runtimeconfig/     APP_ENV, LOG_LEVEL and the three credentials, by injected lookup
internal/logging/           slog factory
internal/ui/                pickers, confirmations, theme
internal/utils/             XDG paths
internal/tomledit/          new: comment-safe Set and Delete
internal/manifest/          new: read, validate, edit
internal/lock/              new: canonical read and write, validate, staleness
internal/platform/          new: Platform interface and its types
internal/catalog/           new: Catalog interface, plus direct and auto (fallback)
internal/resolve/           new: choose version, dependencies, pairing; pure
internal/jar/               new: wraps lucy for mod IDs and fingerprint; sha1, sha512
internal/install/           new: plan, apply, transaction, state
internal/pkgio/             new: importers and exporters
internal/license/           new: bundling decision; pure
internal/launcher/          new: Launcher interface and its types
internal/server/            new: Java choice, NeoForge install, EULA check, start and watch
internal/adapters/httpx/    new: one http.Client from httpkit, httpcache and rate; adds retry
internal/adapters/fetch/    new: shared cache over httpkit/download and errgroup
internal/adapters/modrinth/, curseforge/, github/     new: implement Platform over the libraries
internal/adapters/moddex/   new: implements Catalog
internal/adapters/git/      new: system git
internal/adapters/prism/, pandora/, cmdlauncher/      new: implement Launcher
internal/adapters/editor/, tty/                       existing
```

Imports point downwards only: `cmd/packdex` → `app`, `workflow` → feature packages and adapters →
`platform`, `catalog` → `domain`, `errors`. `ui` is imported only by `cmd/packdex`. `app` constructs
adapters; `workflow` receives them as interfaces in `Deps`. No global state, no `init` registration.

Where the original plan differs:

| Original | Here | Why |
|---|---|---|
| `internal/cli` | `cmd/packdex` | `just docs-generate` builds the command pages from `cmd/<name>/*.go` |
| `internal/app`, one function per command | `internal/workflow` | The template separates wiring (`app`) from logic (`workflow`) |
| `internal/model` | `internal/domain` | Same role |
| `app.Error` | `internal/errors.Error` | Lower packages must create it and cannot import `app` |
| HTTP, download and API packages at the top level | `internal/adapters/` | The template's place for external systems |
| Editing inside `internal/manifest` | `internal/tomledit` | `config set` needs it too |

### Core interfaces

```go
// platform: can supply a file that can be verified.
type Platform interface {
    Name() domain.Source
    Project(ctx context.Context, ref string) (Project, error)
    Projects(ctx context.Context, ids []string) (map[string]Project, error)
    Releases(ctx context.Context, id string, f Filter) ([]Release, error)
    ByHash(ctx context.Context, h []Hashes) (map[Hashes]Release, error)
    Open(ctx context.Context, f domain.FileRef) (io.ReadCloser, error)
}

// catalog: finds and describes projects; never supplies downloads.
type Catalog interface {
    Search(ctx context.Context, q Query) ([]Hit, error)
    Lookup(ctx context.Context, ref Ref) (Identity, error) // IDs on both platforms
    Counterparts(ctx context.Context, id Identity, on domain.Source, f Filter) ([]Candidate, error)
    Info(ctx context.Context, id Identity) (Info, error)
}

// launcher: another program that owns the account and starts the game.
type Launcher interface {
    Name() domain.LauncherName
    Instances(ctx context.Context) ([]Instance, error)
    Create(ctx context.Context, s Spec) (Instance, error)
    SetVersions(ctx context.Context, i Instance, s Spec) error
    Running(ctx context.Context, i Instance) (RunState, error) // yes, no or unknown
    Start(ctx context.Context, i Instance, j Join) error
}

// Pure, so tested without a network.
func resolve.ChooseRelease(rs []platform.Release, rule Rule) (platform.Release, error)
func resolve.PairBySize(file domain.FileRef, cs []catalog.Candidate) (domain.Pairing, *catalog.Candidate)
func install.Plan(want Wanted, state State, disk Disk) []Action
```

GitHub implements only part of `Platform`, so its unsupported methods return `ErrUnsupported`.
`cmd/packdex` alone maps error codes to exit codes (§8).

### Template behaviour that must change

Found by reading and running the template. All of it is handled by task 1.1.

| Now | Needed |
|---|---|
| The root command accepts any arguments, so a mistyped command opens the file-browser TUI | `NoArgs`; bare `packdex` prints help; unknown command exits 2 |
| `--config` exists only on the root command, and `config` ignores it | Persistent flag, honoured everywhere |
| A broken config is silently replaced by defaults; unknown keys and a missing `--config` file are ignored | Each is an error naming the file (exit 2) |
| Config is also read from `./.packdex/config.toml` | Dropped. packdex uses `.packdex/` for its own data, and a cloned pack must not choose your `editor` command, cache folder or API keys |
| `Manager.Save` rewrites the whole file | `config set` edits in place through `tomledit` |
| Every failure exits 1; no context or signal handling | Codes from §8; `signal.NotifyContext` with `ExecuteContext` |
| `testutil.RunCLI` merges stdout and stderr | Return them separately, since `--json` must be the only thing on stdout |

### Quality gates

`just check` must pass for every task.

- **Coverage:** add each new package to `RUNTIME_PACKAGES` in the `Makefile` when it lands, so the 80%
  minimum applies to it.
- **anti-slop:** no `any` parameters or results, no `map[string]any` in fields or signatures, no
  replaced package variables in tests. So: a generic `Envelope[T]` for `--json`, structs for all API
  data, and an injected clock and `http.RoundTripper`. The envelope and `Platform` shapes were linted and pass.
- **Licenses:** a new dependency must be MIT, BSD, ISC or Apache-2.0, and `just audit` must pass.
- **gosec:** expect findings for sha1 (required by `.mrpack`), running `git`, Java and launchers, unpacking archives, and
  files not limited to 0600 (a server account must read `mods/`). Suppress each on its line with
  `//nolint:gosec // reason`; never disable the rule for the repository.
- **Docs:** a new command or flag updates `README.md`, `just docs-generate` output and tests. A new
  setting updates `example-config.toml`, `CONFIG.md`, `config_init.go` and its schema. A new variable
  updates `sample.env`.

## 2. Tasks

### M0: Checks before building

| # | Task | Size | Done when |
|---|---|---|---|
| 0.1 | Script: sample ~200 less popular NeoForge mods on both platforms, apply §5.3, compare with CurseForge sha1 | S | Report shows correct, wrong, `pending` and `none` counts |
| 0.2 | Get a license for the template code. `imdevan/go-cli-template`, the origin of most of this repository, has none, so it cannot be relicensed as MIT | S | Written permission or an upstream license, or that code replaced; `LICENSE` added |

**0.1** needs a CurseForge key. **Gate for 2.5 and 3.3:** any wrong match means tightening §5.3 and
rerunning. If wrong matches remain, keyless CurseForge export needs an explicit flag.
It does not block M1.

**0.2** blocks any public release. Start it first, because it waits on someone else. The parts from
`go-agentic-template` are BSD-2-Clause and fine under MIT if `third_party/` keeps their notice.

### M1: Import and local install

| # | Task | Size | Needs | Done when |
|---|---|---|---|---|
| 1.0 | Turn the template into packdex (see below) | S | | `just check` passes; no `go-cli-template` left outside `MERGE_NOTES.md`, `plan/` and `third_party/` |
| 1.1 | CLI shell: fix the template behaviour listed above; `--json` envelope, exit codes, `internal/errors`, config keys and credentials (§7, §8); CI tests on Linux, macOS and Windows | M | 1.0 | A mistyped command exits 2; a test finds no credential in any output; CI passes on all three |
| 1.2 | `domain`: keys, paths, enums (§1) | S | 1.1 | Path cases pass; fuzzing finds no escape |
| 1.3 | `tomledit`: comment-safe `Set` and `Delete`; `manifest`: strict read, validate (§2); `config set` | M | 1.2 | Editing changes only the intended bytes |
| 1.4 | `lock`: canonical write, validate, staleness (§3) | M | 1.2 | Read then write of the example gives identical bytes |
| 1.5 | `httpx`: combine `httpkit`, `httpcache` and `rate`; add retry | S | 1.1 | Retry, `Retry-After`, ETag and credential-on-redirect tests pass |
| 1.6 | `modrinth` platform over the fork, with context wrapper; side from `environment`, else `client_side`/`server_side` | S | 1.5 | Fixture tests; bulk hash lookup; cancelling stops a call |
| 1.7 | `curseforge` platform over `go-curseforge`, plus the two missing calls; own key, manual downloads. Loader is filtered here from `gameVersions` | M | 1.5 | Fixture tests; clear message without a key |
| 1.8 | `jar`: hashes; fingerprint and mod IDs, including nested jars, through `lucy` | S | 1.1 | Fingerprint matches known CurseForge values |
| 1.9 | `fetch`: cache keyed by sha512 over `httpkit/download`, limits, resume | S | 1.5 | A corrupt or wrong-size file never enters the cache |
| 1.10 | Import `.mrpack` | M | 1.3, 1.4, 1.6, 1.8 | A real pack imports |
| 1.11 | Import CurseForge zip | M | 1.7, 1.10 | A real pack imports |
| 1.12 | Import packwiz | M | 1.10 | A real pack imports |
| 1.13 | `install` into a folder, state, transaction (§4.3), using `safefs` and `flock` | L | 1.9 | Every row of the §4.3 table is tested; kill at each step recovers |
| 1.14 | `init`, `ls`, `capture` | M | 1.13 | One pack of each format imports and launches |
| 1.15 | `run server`, `--check`, `--accept-eula` (§4.5) | M | 1.13 | A real pack's server starts; a pack with a missing dependency exits 8; a wrong default Java is not used; `--yes` never accepts the EULA |
| 1.16 | `launcher list`, `link`, `create`; `play`; Prism (§4.4) | M | 1.13 | A created instance launches the pack; a running or mismatched instance is refused |
| 1.17 | Pandora | S | 1.16 | Same tests, with a build that has `list` and one that does not |
| 1.18 | cmd-launcher | S | 1.16 | Same tests; game exit is reported |

`url` and `local` sources are read by 1.10 and installed by 1.13.

**Task 1.0 in detail.** Tried on a copy of this repository: `just sync` works and tests still pass, but
it does not reach everything.

1. Edit `internal/package/package.toml`: name, `package_name`, module, both descriptions, version
   `0.0.0`, and the homepage, repository, author and docs fields, which still point at the template's author.
2. Raise Go to 1.27.5 in `go.mod`, `AGENTS.md` and `README.md` (CI reads `go.mod`). Lint, race tests and
   the Windows build passed with no other change. Add each library in the task that first uses it.
3. Run `just sync`. It renames `cmd/go-cli-template`, `go.mod`, imports, `justfile`, `release.yml`
   and the README title.
4. Fix by hand what it misses: `Makefile`, the comment in `main.go`, and all other text in `README.md`,
   `INSTALL.md`, `CONFIG.md`, `CONTRIBUTING.md`, `AGENTS.md` and `docs/src/styles/custom.css`.
5. Remove the examples: `greet`, `internal/greeting` (also from `RUNTIME_PACKAGES`), the file-browser
   TUI in `root.go`, `interactive_default`, the docs example pages, and the unused `clipboard`, `icon`
   and `shell` adapters and `utils/time.go`.
6. Run `just docs-generate`. Pushing to `main` deploys the docs site, so do this before merging.
7. Add `packdex.lock text eol=lf` and `*.golden -text` to `.gitattributes`, or Windows checkouts break
   the byte-for-byte tests. Point `AGENTS.md` at `plan/`.

**CI in 1.1:** keep the `quality` job on Linux, since `make check` needs a POSIX shell. Add a matrix job
that runs `go build ./...` and `go test -race ./...` on all three systems, and add it to `ci_result`.

**Launchers and `run server` (1.15 to 1.18).** Checked on 2026-12-29:

- *NeoForge server:* installing 21.1.269 took 21 s and 184 MB. On a computer whose default Java was 17,
  starting it failed; with the installed Java 21 it ran up to the EULA. Beyond the EULA is untested, so
  confirm the exact "ready" log line, and the 1.20.1 installer, which is a separate artifact.
- *Prism:* options and file layout read from its source; no instance was started. It has no command to ask
  whether an instance runs. Look for a Java process using the game folder; otherwise answer "unknown".
  If Prism is open it holds instance settings in memory, so change versions only while it is closed.
- *Pandora:* read from your fork's source and `--help`. `list --json`, `kill`, `--world`, `--server` and
  `--account` are on the fork's branch `feat/expand-cli-options`, not in upstream, which has only
  `--run-instance`. Without `list`, read `instances/*/info_v1.json`. `list --json` returns no path; the
  folder name is the instance name. Whether it can install NeoForge for 1.20.1 is unconfirmed.
- *cmd-launcher:* `instance create packtest -l neoforge -v 1.21.1 --loader-version 21.1.269` worked; no game was
  started. Use the program, not its Go packages: importing them creates `~/.minecraft` at startup, and
  signing in would need our own Microsoft app approval. Users sign in once with `cmd-launcher auth login`.

Test the adapters with fake launcher programs that record their arguments, so CI needs no account.
Test `internal/server` with a fake Java, and run one real `run server --check` nightly. Only do so once a
maintainer has accepted the EULA for that job.

### M2: Catalog and pairing

| # | Task | Size | Needs | Done when |
|---|---|---|---|---|
| 2.1 | `direct` catalog | M | 1.6, 1.7 | Search and lookup work with no ModDex code present |
| 2.2 | ModDex client, hand-written over `httpkit`: lookup, batch, files, search, project, dependencies | M | 1.5 | Fixture tests for every error code used |
| 2.3 | `auto` fallback and outage breaker | M | 2.1, 2.2 | Same test suite passes with ModDex up, down, slow, limited and answering 404 |
| 2.4 | `search`, `info` with ModDex credit; `internal/ui` picker for `ambiguous` | S | 2.3 | Ratings show "Reviews from ModDex" and a link |
| 2.5 | Pairing by sha1, fingerprint and size; `pair` | L | 0.1, 1.8, 2.3 | §5.3 table tests, including the MezzConfig case; never weakens a pairing |

### M3: Exports

| # | Task | Size | Needs | Done when |
|---|---|---|---|---|
| 3.1 | `license` decision (§6.3) over `go-spdx` | S | 1.4 | Every row tested |
| 3.2 | Export `.mrpack` | M | 3.1 | Golden file; same input gives identical bytes; launches in Prism and the Modrinth App |
| 3.3 | Export CurseForge zip | M | 2.5, 3.1 | Golden file; launches in the CurseForge App; 1.20.1 loader ID confirmed |
| 3.4 | Export server pack | S | 3.1, 1.15 | A server starts from it, checked as in `run server --check` |
| 3.5 | `export --check`, `--strict`, `bundled.md` | S | 3.2, 3.3 | Reports all problems at once, writes nothing |

### M4: Editing

| # | Task | Size | Needs | Done when |
|---|---|---|---|---|
| 4.1 | Version choice (§5.1) | M | 1.6 | Table tests, including 1.20.1 and `forge` tags |
| 4.2 | Dependency resolution across sources (§5.2) | L | 4.1, 2.5 | A CurseForge-only mod reuses a library installed from Modrinth |
| 4.3 | `add`, `rm`, orphan removal | M | 4.2, 1.3 | Failure leaves both files unchanged; without a terminal, or with `--json` or `--yes`, an ambiguous mod exits 4 and never prompts |
| 4.4 | `update`, `--check`, `pin` | M | 4.2 | Paired files move together or warn |
| 4.5 | GitHub source over `go-github`; `add` for URL and local files | M | 4.3 | One of each installs and exports |
| 4.6 | `why`, `diff` | S | 4.3 | Markdown output usable as a changelog |

### M5: Servers and release

| # | Task | Size | Needs | Done when |
|---|---|---|---|---|
| 5.1 | `install <git-url>` with `--ref` | M | 1.13 | Tag, branch, commit and private repo work |
| 5.2 | Server tests: update, interrupted update, edited config | M | 5.1 | All pass on Linux and Windows |
| 5.3 | `audit` | M | 2.3 | Delisted, archived, incompatible, unpaired and disclosures reported |
| 5.4 | Dynamic completions for mod keys; docs; schemas moved to `docs/public/schemas/`; release through `just release` | M | all, 0.2 | A new user can import and export from the docs alone |
| 5.5 | Read the ModDex and CurseForge terms, ask ModDex about the name | S | | Answers written down |

**Release (5.4).** Use the template's `go-cli-package`, not GoReleaser. It already builds Linux and
macOS (amd64, arm64) and Windows (amd64), and handles Homebrew and AUR. Three gaps:
add a `SHA256SUMS` file; add third-party license notices, which the BSD and Apache libraries require;
and pin its version in the `justfile`, which installs `@latest`.

**Do 5.5 early.** It is listed here because it blocks release, but a bad answer could change the
design. Critical path: 1.0 → 1.1 → 1.2 → 1.4 → 1.10 → 2.5 → 3.3 → 4.2 → 5.x. After 1.5, tasks 1.6 to 1.9
can be done in parallel.

## 3. Testing

- **Unit:** `resolve`, `license` and install planning are pure functions with table tests.
- **Schemas:** shared valid and invalid cases run through both the schema and the Go validator.
- **Commands:** in-process through `testutil`, with temporary XDG folders and injected dependencies.
- **API clients:** recorded responses served by `httptest`. No live network in normal CI.
- **Golden files:** all exports, byte for byte. Keep fixtures in each package's `testdata/`;
  `testutil.FixturesPath` is relative to the repository root, but Go runs tests in the package folder.
- **Fuzzing:** paths, manifest edits, archive imports.
- **Crash tests:** stop `install` after each step, rerun, compare with a clean install.
- **Nightly:** a few live calls to each API, to notice contract changes. Skipped without secrets.
- **By hand, before release:** launch exports in Prism, the Modrinth App and the CurseForge App.

Normal CI should finish in minutes. Packages run in parallel, and fuzzing gets a short fixed budget
in CI with longer runs nightly.

## 4. Risks

| Risk | Handling |
|---|---|
| Size pairing picks the wrong file | M0 gate, §5.3 tie-breaks, `--strict`, sha1 when a key exists |
| A launcher changes its files or options | One adapter each; check `--help` and file versions, refuse what is unknown |
| Installing into a running game | Refuse when known, warn when unknown; keep the §4.3 transaction |
| A young library breaks or is abandoned | Exact pins, one adapter per library, fixture tests; licenses allow a fork |
| `go-toml` `unstable` API changes | Pinned version, one package, byte-level tests |
| Atomic replace differs on Windows, or a running server holds jars open | Transaction log, Windows CI, clear "stop the server first" error |
| The template's author does not grant a license | 0.2 first; the replaceable code is mainly `internal/ui`, `internal/config` and the command files |
| ModDex terms or objection to the name | 5.5 early; `direct` catalog works alone |
| CurseForge terms on stored data | Lock keeps IDs and hashes, no URLs; confirm in 5.5 |
| Unknown licenses are bundled by default | Warning, `bundled.md`, `--strict` |

## 5. Start here

Send the request for 0.2, then 1.0, 1.1, 1.2, and 1.4 with [the example lock](examples/my-pack/packdex.lock)
as the first test. None of it needs an API key.
