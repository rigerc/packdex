# packdex implementation plan

Builds what [SPEC.md](SPEC.md) defines. Section numbers like §5.3 refer to it. Each task is meant to
be one reviewable pull request. Size: S, M, L, relative to each other.

## 1. Foundations

**Go** 1.27 (installed here). Module path: `github.com/<owner>/packdex`, to be decided.

| Need | Choice | Note |
|---|---|---|
| CLI | `spf13/cobra` 1.10 | `RunE`, `ExecuteContext`, silence built-in errors |
| TOML | `pelletier/go-toml/v2` 2.4 | Decode strictly. Its `unstable` parser gives byte offsets for keys, values and comments, checked with a small test program. Pin the version; keep it inside `internal/manifest` |
| Schema tests | `santhosh-tekuri/jsonschema/v6` + `dlclark/regexp2` | Tests only. Go's own regex engine cannot compile the path patterns |
| Everything else | Standard library | `net/http`, `encoding/json`, `archive/zip`, `log/slog`, `os/exec` for Git |

Runtime validation is Go code with good messages. The JSON Schemas serve editors and tests, and a
test proves both agree on the same cases.

### Packages

```
cmd/packdex/          main: signals, exit codes
internal/cli/         commands, flags, prompts, text and JSON output
internal/app/         one function per command; no printing, no os.Exit
internal/model/       Key, RelPath, Side, Source, FileRef, Pairing; no imports from the project
internal/manifest/    read, validate, comment-safe edit
internal/lock/        read, write canonically, validate, staleness
internal/httpx/       client: User-Agent, retry, Retry-After, rate limits, ETag cache
internal/platform/    Platform interface; modrinth/, curseforge/, github/
internal/catalog/     Catalog interface; moddex/, direct/, auto (fallback)
internal/resolve/     choose version, dependencies, pairing; no network code
internal/jar/         mod IDs, sha1, sha512, fingerprint
internal/fetch/       parallel verified downloads, shared cache
internal/install/     plan, apply, transaction, state, Git source
internal/pkgio/       importers and exporters
internal/license/     bundling decision
```

Imports point downwards only: `cli` → `app` → the rest → `model`. No global state and no `init`
registration. Dependencies are passed in through one `app.Deps` struct.

### Core interfaces

```go
// platform: can supply a file that can be verified.
type Platform interface {
    Name() model.Source
    Project(ctx context.Context, ref string) (Project, error)
    Projects(ctx context.Context, ids []string) (map[string]Project, error)
    Releases(ctx context.Context, id string, f Filter) ([]Release, error)
    ByHash(ctx context.Context, h []Hashes) (map[Hashes]Release, error)
    Open(ctx context.Context, f model.FileRef) (io.ReadCloser, error)
}

// catalog: finds and describes projects; never supplies downloads.
type Catalog interface {
    Search(ctx context.Context, q Query) ([]Hit, error)
    Lookup(ctx context.Context, ref Ref) (Identity, error) // IDs on both platforms
    Counterparts(ctx context.Context, id Identity, on model.Source, f Filter) ([]Candidate, error)
    Info(ctx context.Context, id Identity) (Info, error)
}

// resolve: pure, so it is tested without a network.
func ChooseRelease(rs []platform.Release, rule Rule) (platform.Release, error)
func PairBySize(file model.FileRef, cs []catalog.Candidate) (model.Pairing, *catalog.Candidate)
func PlanInstall(want Wanted, state State, disk Disk) []Action
```

`Platform` replaces the smaller `Provider` sketch in PLAN.md. GitHub implements only part of it, so
its unsupported methods return `ErrUnsupported`.

Errors: one `app.Error{Code, Message, Hint, Entries, Err}`. `cli` alone maps codes to exit codes (§8).

## 2. Tasks

### M0: Pairing check

| # | Task | Size | Done when |
|---|---|---|---|
| 0.1 | Script: sample ~200 less popular NeoForge mods on both platforms, apply §5.3, compare with CurseForge sha1 | S | Report shows correct, wrong, `pending` and `none` counts |

Needs a CurseForge key. **Gate for 2.5 and 3.3:** any wrong match means tightening §5.3 and
rerunning. If wrong matches remain, keyless CurseForge export needs an explicit flag.
It does not block M1.

### M1: Import and local install

| # | Task | Size | Needs | Done when |
|---|---|---|---|---|
| 1.1 | Repo, CI on Linux, macOS and Windows, lint, `--version` | S | | CI passes on all three |
| 1.2 | `model`: keys, paths, enums (§1) | S | 1.1 | Path cases pass; fuzzing finds no escape |
| 1.3 | `manifest`: strict read, validate, comment-safe `Set` and `Delete` (§2) | M | 1.2 | Editing changes only the intended bytes |
| 1.4 | `lock`: canonical write, validate, staleness (§3) | M | 1.2 | Read then write of the example gives identical bytes |
| 1.5 | `httpx` | M | 1.1 | Retry, `Retry-After`, ETag and credential-on-redirect tests pass |
| 1.6 | `modrinth` platform | M | 1.5 | Fixture tests; bulk hash lookup |
| 1.7 | `curseforge` platform, own key, manual downloads | M | 1.5 | Fixture tests; clear message without a key |
| 1.8 | `jar`: hashes, fingerprint, mod IDs including nested jars | M | 1.1 | Fingerprint matches known CurseForge values |
| 1.9 | `fetch`: cache keyed by sha512, limits, resume by retry | M | 1.5 | A corrupt or wrong-size file never enters the cache |
| 1.10 | Import `.mrpack` | M | 1.3, 1.4, 1.6, 1.8 | A real pack imports |
| 1.11 | Import CurseForge zip | M | 1.7, 1.10 | A real pack imports |
| 1.12 | Import packwiz | M | 1.10 | A real pack imports |
| 1.13 | `install` into a folder, state, transaction (§4.3) | L | 1.9 | Every row of the §4.3 table is tested; kill at each step recovers |
| 1.14 | `init`, `ls`, `capture`, `config set`, `--json`, exit codes | M | 1.13 | One pack of each format imports and launches |

`url` and `local` sources are read by 1.10 and installed by 1.13.

### M2: Catalog and pairing

| # | Task | Size | Needs | Done when |
|---|---|---|---|---|
| 2.1 | `direct` catalog | M | 1.6, 1.7 | Search and lookup work with no ModDex code present |
| 2.2 | ModDex client: lookup, batch, files, search, project, dependencies | M | 1.5 | Fixture tests for every error code used |
| 2.3 | `auto` fallback and outage breaker | M | 2.1, 2.2 | Same test suite passes with ModDex up, down, slow, limited and answering 404 |
| 2.4 | `search`, `info` with ModDex credit | S | 2.3 | Ratings show "Reviews from ModDex" and a link |
| 2.5 | Pairing by sha1, fingerprint and size; `pair` | L | 0.1, 1.8, 2.3 | §5.3 table tests, including the MezzConfig case; never weakens a pairing |

### M3: Exports

| # | Task | Size | Needs | Done when |
|---|---|---|---|---|
| 3.1 | `license` decision (§6.3) | S | 1.4 | Every row tested |
| 3.2 | Export `.mrpack` | M | 3.1 | Golden file; same input gives identical bytes; launches in Prism and the Modrinth App |
| 3.3 | Export CurseForge zip | M | 2.5, 3.1 | Golden file; launches in the CurseForge App; 1.20.1 loader ID confirmed |
| 3.4 | Export server pack | S | 3.1 | A server starts from it |
| 3.5 | `export --check`, `--strict`, `bundled.md` | S | 3.2, 3.3 | Reports all problems at once, writes nothing |

### M4: Editing

| # | Task | Size | Needs | Done when |
|---|---|---|---|---|
| 4.1 | Version choice (§5.1) | M | 1.6 | Table tests, including 1.20.1 and `forge` tags |
| 4.2 | Dependency resolution across sources (§5.2) | L | 4.1, 2.5 | A CurseForge-only mod reuses a library installed from Modrinth |
| 4.3 | `add`, `rm`, orphan removal | M | 4.2, 1.3 | Failure leaves both files unchanged |
| 4.4 | `update`, `--check`, `pin` | M | 4.2 | Paired files move together or warn |
| 4.5 | GitHub source; `add` for URL and local files | M | 4.3 | One of each installs and exports |
| 4.6 | `why`, `diff` | S | 4.3 | Markdown output usable as a changelog |

### M5: Servers and release

| # | Task | Size | Needs | Done when |
|---|---|---|---|---|
| 5.1 | `install <git-url>` with `--ref` | M | 1.13 | Tag, branch, commit and private repo work |
| 5.2 | Server tests: update, interrupted update, edited config | M | 5.1 | All pass on Linux and Windows |
| 5.3 | `audit` | M | 2.3 | Delisted, archived, incompatible, unpaired and disclosures reported |
| 5.4 | Completions, docs, published schemas, GoReleaser | M | all | A new user can import and export from the docs alone |
| 5.5 | Read the ModDex and CurseForge terms, ask ModDex about the name | S | | Answers written down |

**Do 5.5 early.** It is listed here because it blocks release, but a bad answer could change the
design. Critical path: 1.1 → 1.2 → 1.4 → 1.10 → 2.5 → 3.3 → 4.2 → 5.x. After 1.5, tasks 1.6 to 1.9
can be done in parallel.

## 3. Testing

- **Unit:** `resolve`, `license` and install planning are pure functions with table tests.
- **Schemas:** shared valid and invalid cases run through both the schema and the Go validator.
- **API clients:** recorded responses served by `httptest`. No live network in normal CI.
- **Golden files:** all exports, byte for byte.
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
| `go-toml` `unstable` API changes | Pinned version, one package, byte-level tests |
| Atomic replace differs on Windows, or a running server holds jars open | Transaction log, Windows CI, clear "stop the server first" error |
| ModDex terms or objection to the name | 5.5 early; `direct` catalog works alone |
| CurseForge terms on stored data | Lock keeps IDs and hashes, no URLs; confirm in 5.5 |
| Unknown licenses are bundled by default | Warning, `bundled.md`, `--strict` |

## 5. Start here

1.1, 1.2, then 1.4 with the example lock as the first test. None of it needs an API key.
