# Loader version checking and init picking the latest NeoForge: plan

Exact formats: [SPEC.md](SPEC.md). Tasks: [IMPLEMENTATION.md](IMPLEMENTATION.md). Where they differ
from this document, they win. Status: items 1–5 done (loader line check, `internal/loader` with the maven lookup, fallback
table and range parser, `init` picking the newest version, resolver plumbing with stored
requirements, the jar requirement check and the lock field); item 6's code-side doc notes are
in SPEC and the schemas, pages are current. Researched
2026-12-29 against the live Modrinth v2 and CurseForge REST APIs, the NeoForge maven, packwiz
`170b22d` and Pakku `3fe8b9c` (the same revisions as [PLAN.md](PLAN.md)).

## 1. The bug

Mods install into a pack whose `loader.version` cannot run them. Four causes, all found in the
code:

1. **No pack-level check.** `internal/manifest/manifest.go` and `internal/lock/validate.go` only
   require `loader.version` to be non-empty. `model.CheckMinecraft` (`internal/model/path.go`) has
   no loader counterpart, so a pack can pair `minecraft = "1.21.1"` with
   `version = "20.6.88"` (a 1.20.6 build) or a version that does not exist.
2. **The resolver cannot see the loader version.** `FilterFor` and `loaderRules`
   (`internal/resolve/choose.go`) match files by Minecraft version and loader *name* only; the
   `pack` struct (`internal/resolve/deps.go`) carries `minecraft` and the loader name, not
   `loader.version`.
3. **Jar-declared requirements are thrown away.** A mod's required loader version lives in
   `META-INF/neoforge.mods.toml` `[[dependencies]]` (`modId = "neoforge"`,
   `versionRange = "[21.1.65,)"`). `internal/jar/modids.go` reads only the `modId` values, even
   though resolution already downloads the jar to get them.
4. **A loader version bump re-resolves nothing.** `newSession` (`internal/resolve/deps.go`) calls
   a pack changed only when the loader *name* changed.

## 2. What the platforms and other tools give us

Neither platform API returns a loader version requirement, so there is nothing to pre-filter on:

| Source | Loader version requirement |
|---|---|
| Modrinth version object | No. `dependencies[]` is `{project_id, version_id, dependency_type}` (exact pins, no ranges); `loaders[]` is names; `game_versions[]` is Minecraft. |
| CurseForge file object | No. `dependencies[]` is `{modId, relationType}`; `gameVersions[]` is a flat string list mixing Minecraft versions and loader names. |

Prior art has the same gap. packwiz stores the loader version in `pack.toml [versions]`
unvalidated, matches files by Minecraft version plus loader *name* (its own Modrinth PR describes
the check as "any of the dependencies in `pack.toml#Versions` present in the mod loaders array"),
and never parses jar metadata in the install paths. Pakku stores loaders as a name-to-version map
and deliberately allows any combination of loader versions and Minecraft versions (multi-loader,
Sinytra Connector support); `ProjectFile` has no loader-version field. So packdex cannot borrow
this logic: the fixes below go beyond both tools.

The NeoForge maven exposes the list of versions as JSON:
`https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/<artifact>`, where the
artifact is `forge` for Minecraft 1.20.1 and `neoforge` otherwise, and versions are sorted
ascending. Tested live 2026-12-29; the observed scheme is:

| Minecraft | Loader line | Newest release |
|---|---|---|
| 1.20.1 | `47.1.x` (forge artifact) | 47.1.106 |
| 1.20.2 | `20.2.x` | 20.2.93 |
| 1.20.4 | `20.4.x` | 20.4.253 |
| 1.20.6 | `20.6.x` | 20.6.144 |
| 1.21.0 | `21.0.x` | 21.0.167 |
| 1.21.1 | `21.1.x` | 21.1.269 |
| 1.21.3 | `21.3.x` | 21.3.100 |
| 1.21.4 | `21.4.x` | 21.4.161 |
| 1.21.5 | `21.5.x` | 21.5.101 |
| 1.21.8 | `21.8.x` | 21.8.57 |
| 1.21.10 | `21.10.x` | 21.10.64 |
| 1.21.11 | `21.11.x` | 21.11.48 |
| 26.1+ | the full Minecraft version plus a build | 26.1.2.130 for 26.1.2 only |

Some lines have releases only as `-beta` suffixes (1.21.2, 1.21.6, 1.21.7, 1.21.9, 26.1, 26.1.1, 26.4); the
lookup must treat those as no release and say so.

## 3. Decisions

D1. **The loader version is validated structurally wherever it enters the pack** — manifest
parse, lock validation, init, import. The check is offline: it compares the loader major against
the Minecraft version line with the table above, not against the network. New
`model.CheckLoaderVersion(minecraft, loader)` next to `CheckMinecraft`, reusing
`CodeManifestInvalid` and `CodeLockInvalid`; no new exit code.

D2. **Init no longer asks for a loader version; it picks the newest release for the requested
Minecraft version.** `--loader-version` stays as an override for pinning (a beta line, an older
build). Whatever version ends up in the manifest, D1 has validated it. If the maven lookup fails,
init falls back to a hardcoded table of the newest known releases (section 4) and says so; a line
with no release at all still fails, listing the betas and the `--loader-version` hint. The
interactive prompt for a NeoForge version is dropped.

D3. **The resolver carries the loader version** (`pack.loaderVersion`, filled from
`m.Loader.Version`) so that anything downstream of resolution can check against it.

D4. **Jar requirements are read once and kept.** `internal/jar` grows a `Requirements(path)`
reader for the `[[dependencies]]` tables of `neoforge.mods.toml` and `mods.toml` (mod ID plus
`versionRange`, same size limits and `${...}` placeholder handling as `modids.go`; unexpanded
placeholders are skipped). `resolve.Download` grows `Requires` and the fetcher fills it. The
resolver evaluates `neoforge`/`forge` ranges against the loader version and `minecraft` ranges
against the Minecraft version, and **stores the parsed ranges in the lock entry**. Persisting
them is what makes the check work later without a re-download — see section 5. The lock schema
gains an additive field (`lock_version` stays 1; older locks simply have none until
re-resolved).

D5. **An unsatisfied requirement is a resolution error, `--force` makes it a warning.** New code
`loader_unsatisfied` in the exit 4 group, naming the entry, the required range and the pack's
loader version, hinting at raising `loader.version` or pinning another file. This mirrors the
declared-incompatibility handling in `internal/resolve/deps.go`.

D6. **A loader version bump re-resolves.** `newSession` includes
`current.Loader.Version != m.Loader.Version` in `packChanged`. Stash, pins and pairing fallout
must be covered by tests; this is also what makes D4's stored ranges get re-read on a bump.

D7. **Maven version ranges get a small parser** in `internal/loader` (or `internal/model`):
`[21.1.0,)`, `[21,)`, `[a,b]`, `[a]`; a bare version is a recommendation that anything satisfies. Loader versions are numeric component lists, so the
comparison is component-wise numeric with missing components as zero; unparseable ranges are
reported as unreadable metadata with a warning, and not checked.

## 4. Init looking up the latest version

New package `internal/loader`:

- `Latest(ctx, minecraft) (string, error)` queries the maven versions endpoint for the right
  artifact, drops `-beta`/`-alpha`/snapshot entries, keeps those matching the Minecraft version's
  line, and returns the greatest by component-wise numeric comparison. For 1.20.1 the versions
  carry the `1.20.1-` prefix that `internal/app/install.go` already knows to strip.
- `Fallback(minecraft) (string, bool)` returns the newest release known at build time, from a
  hardcoded table compiled from the live maven (research date in the header above):
  1.20.1 → 47.1.106, 1.20.2 → 20.2.93, 1.20.4 → 20.4.253, 1.20.6 → 20.6.144,
  1.21.0 → 21.0.167, 1.21.1 → 21.1.269, 1.21.3 → 21.3.100, 1.21.4 → 21.4.161,
  1.21.5 → 21.5.101, 1.21.8 → 21.8.57, 1.21.10 → 21.10.64, 1.21.11 → 21.11.48, 26.1.2 → 26.1.2.130,
  26.2 → 26.2.0.95, 26.3 → 26.3.0.119. Only lines with releases are in it;
  a beta-only line falls through. The line mapping (Minecraft version to expected loader major)
  is shared with `model.CheckLoaderVersion` so the two cannot drift apart.
- Errors are `*model.Error` with `CodeNetwork` (lookup failed) or `CodeNoVersion` (no release for
  that line, naming the betas that exist).
- No credentials, read-only GET; `internal/app/init.go` calls it through `app.Deps` like the
  other network clients, so tests inject a fake.

Behaviour of `packdex init`:

- `--loader-version` given: used and validated by D1; no lookup.
- `--loader-version` omitted: lookup; on failure, fall back to `Fallback`. The fallback version
  is still validated by D1, and init prints a warning naming the fallback, for example
  `NeoForge version from the built-in table (maven.neoforged.net unreachable); it may be older
  than the current latest`. A `CodeNoVersion` line falls through with no release to offer, so
  init still fails there.
- The `--minecraft`/`--loader-version` usage message and the `internal/cli/init.go` prompt change
  accordingly.

The table goes stale by design; the warning covers it, and the next `update` on a networked
machine can be followed by re-creating the pack or hand-editing `packdex.toml`. Adding a refresh
command is follow-up work, not part of this plan.

## 5. When each check actually runs

| Situation | D1 structural | D4 jar ranges |
|---|---|---|
| `init`, `import`, any manifest parse or lock validation | always | n/a |
| New or newly-chosen file (`add`, `update`, dependency expansion, repin) | always | yes (jar downloaded) |
| Re-resolved entry keeping the same file ID | always | stored ranges only |
| `loader.version` bumped | always | stored ranges (D6 re-resolves first) |
| Git or folder pack installed as locked | always (lock validation) | stored ranges |
| Resource packs, shaders | always | n/a, never checked |
| Jar with no dependency block, unreadable metadata or `${...}` ranges | always | skipped with a warning |

D1 covers the gross cases completely; D4 catches the within-line minimums (a 21.1.65 floor on a
21.1.2 pack) for every entry whose ranges are known.

## 6. Work breakdown

1. `model.CheckLoaderVersion` + tests; wire into manifest parse, lock `checkPack`, `Init`
   (replacing the missing check behind the current usage error), `internal/pkgio/import.go` via
   the existing validation, `internal/server/loader.go`.
2. `internal/loader` (`Latest`, `Fallback`, the range parser) + tests; add to `COVERED_PACKAGES`.
3. Init by default picks the latest version; CLI flag help, prompt and text output updated.
4. Resolver plumbing: `pack.loaderVersion`, D6, and the stored-ranges field of the lock with
   schema, `spec/examples/`, encode/decode tests.
5. Jar requirement reader + `resolve.Download.Requires` + the resolver check with `--force`
   fallback; tests through `resolve` with a fake `Fetch` and through `jar` (placeholder ranges,
   forge jars for 1.20.1, nested jars).
6. Spec, schema and docs: SPEC sections 3 (loader fields), 5.1, 8 (new error code), the manifest
   and lock schemas, `docs/` pages, README if flag help changes.

`just check` gates every step; live tests stay behind the `live` tag and gain nothing network-new
(the maven endpoint may be exercised there).

## 7. Open

- Should changing the loader version later get a `packdex loader` command (today only init and
  hand-editing set it)? Out of scope here; D6 makes hand-editing safe either way.
- Whether `run server` should offer to bump an outdated loader in the game folder rather than
  only warning (`loader_mismatch` in `internal/app/install.go`). Follow-up work.
- A `--loader-channel` flag for init to accept beta-only lines; today `--loader-version` covers
  that by pinning.
