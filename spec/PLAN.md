# Go modpack CLI on ModDex: research and plan

Exact formats: [SPEC.md](SPEC.md). Tasks: [IMPLEMENTATION.md](IMPLEMENTATION.md). Where they differ
from this document, they win.

Name: `packdex`. License: MIT, not yet settled (section 6). Public open source.
Researched 2026-12-29 against packwiz `170b22d`, Pakku `3fe8b9c` (post-1.6.0) and the live ModDex
API v2.

## 1. The main finding

ModDex cannot be the only backend. It is a read-only catalog, not a file host:

| Needed by a pack tool | ModDex v2 | Where to get it |
|---|---|---|
| Search, filters, ratings | Yes | ModDex |
| CurseForge <-> Modrinth project mapping | Yes | ModDex |
| Files by MC version and loader | Yes, both platforms | ModDex or the platform |
| Direct download URL | No, `download_url` is a web page | Modrinth / CurseForge API |
| sha512 (required by `.mrpack`) | No | Modrinth API, or hash the download |
| sha1 | Modrinth files only | Platform APIs |
| Dependencies | Per project, not per version | Platform APIs |
| CurseForge fingerprint lookup | No | CurseForge API |
| Resource packs, shaders | No, mods and modpacks only | Platform APIs |

So: **ModDex for discovery, identity and quality signals; Modrinth and CurseForge for
resolution and downloads.**

### What that makes possible

Neither packwiz nor Pakku has a cross-platform identity source. Pakku asks the user for
both slugs when they differ (`--cf ferritecore --mr ferrite-core`).

I tested 20 popular mods on NeoForge 1.21.1, starting from the Modrinth slug:

- 20/20 resolved to a CurseForge project ID.
- 20/20 had exactly one CurseForge file with the same byte size as the newest Modrinth file.
- 17/20 also matched by filename. Sodium, ModernFix and Curios did not.

Pair by size first, then use filename and version as supporting evidence. This is needed: two
MezzConfig builds (0.7.3 and 0.7.4) have identical sizes. This is a small
sample of popular mods, so expect worse results in the long tail. Equal size is not proof of
equal content.

A CurseForge `manifest.json` only needs project ID and file ID, and ModDex supplies both.
**CurseForge export can therefore work without a CurseForge API key** for mods that also
exist on Modrinth. Downloading CurseForge-only files still needs a key.

## 2. packwiz and Pakku

| | packwiz | Pakku |
|---|---|---|
| Language, license | Go, MIT | Kotlin/JVM, EUPL-1.2 |
| State | `pack.toml`, `index.toml`, one `.pw.toml` per mod | `pakku.json` (user) + `pakku-lock.json` (generated) |
| Files per mod | One download, one hash | One per platform |
| Targets | Exports to either; mods not from CurseForge are bundled as jars | CurseForge, Modrinth or both |
| Dependencies | Required deps on add | Required deps on add, dependency check on remove |
| Distribution | `serve` + packwiz-installer, auto-updating | Export, server pack, `remote` from Git |
| Extras | pin, migrate, detect | diff, sync, fork, update strategies |

**Take from packwiz:** git-friendly text and pinning. Its code is MIT, so parts can be reused with the notice.

**Take from Pakku:** the config/lock split, multi-platform records, `diff`, server packs,
strict path checks, refusing non-HTTPS downloads that have no hash.

**Avoid:**
- packwiz commands mix logic with `fmt.Println` and `os.Exit`, so they are hard to test or script.
- packwiz update `--all` prints some failures and continues without a failing exit code.
- packwiz has global registries and Viper state.
- Do not copy Pakku code: it is EUPL-1.2 and this project is MIT.
- packwiz's source asks forks to get their own CurseForge key. Do not reuse its key.

## 3. Design

### Pack folder

The pack folder is the **source** and the game folder is **built** from it. They are never the
same folder, so worlds, logs and downloaded jars stay out of Git.

```
my-pack/
├── packdex.toml          you edit      name, versions, mod list
├── packdex.lock          generated     exact files and hashes
├── files/                you edit      copied into the game folder as is
│   ├── common/                         client and server
│   │   ├── config/jei/jei-client.toml
│   │   └── kubejs/server_scripts/recipes.js
│   ├── client/                         client only
│   │   └── options.txt
│   └── server/                         server only
│       └── server.properties
├── jars/                 you add       local jars that are on no site
├── icon.png              optional      used by exports that support it
├── README.md, CHANGELOG.md             optional
├── .gitignore            from `init`   ignores the folders below
│
├── run/                  not in Git    built game folders, for testing
│   ├── client/                         mods/, config/, saves/, logs/
│   └── server/
├── dist/                 not in Git    exports and bundled.md
├── website/              not in Git    the pack's web page, from `site`
└── .packdex/             not in Git
    └── local.toml                      this computer only, such as an instance path
```

Rules:

- A path under `files/<side>/` is the path in the game folder. `client` and `server` win over
  `common`. No glob lists to maintain.
- Exports map directly: `common` to `overrides/`, `client` to `client-overrides/`, `server` to
  `server-overrides/`. A CurseForge zip has only `overrides/`, so it gets `common` + `client`;
  `server` goes into the server pack.
- Downloaded mods never go in the pack folder. They live in the shared user cache and are linked
  or copied into `run/`.
- `jars/` is for your own files. In a public repo, committing someone else's jar redistributes it.
- API keys live in the user config folder or environment, never in the pack. There is no per-pack
  settings file for them, so a cloned pack cannot change your settings.
- Commands find the pack by searching upwards for `packdex.toml`.

**Test loop.** `packdex install` builds `run/client`; `--side server` builds `run/server`. To use
a launcher's instance, run `packdex install --to <instance>` once; the path is remembered in
`local.toml`. Configs changed in-game come back with `packdex capture config/jei`, which copies
them into `files/`. With no path it lists changed and new files, skipping saves, logs and caches.

**On a server or in an instance**, the target folder gets only the game files plus `.packdex/`:

```
server/
├── mods/  config/  world/
└── .packdex/
    ├── state.json        what was installed, with hashes
    └── source/           checkout of the pack's Git repo
```

`install` picks its target in this order: `--to`; the folder remembered in `local.toml`; `run/<side>`
inside a pack folder; otherwise the current folder. It refuses to use the pack folder itself as the
target.

### Files

`packdex.toml` is edited by people:

```toml
format = 1
name = "My Pack"
version = "0.1.0"
minecraft = "1.21.1"
targets = ["modrinth", "curseforge"]

[loader]
name = "neoforge"
version = "21.1.200"

[mods]
sodium = {}
jei = { pin = "19.76.1.484" }
some-mod = { side = "client", channel = "beta" }
cf-only-mod = { source = "curseforge" }
my-fork = { source = "github", repo = "owner/my-fork" }

[sources]
prefer = ["modrinth", "curseforge"]   # order to try when a mod does not set `source`

[resourcepacks]
faithful-32x = {}

[shaders]
complementary-reimagined = {}
```

`packdex.lock` is generated JSON, sorted by key, with a schema version. Each entry holds:

- key, name, type, side, its `dependencies`, and a `request` if it was added on purpose
- `moddex_id`, optional, since shaders and resource packs have none
- `files.modrinth` and `files.curseforge`, each with project ID, file ID, filename, size,
  hashes and URL when available
- `files.github`, `files.url` or `files.local` for mods from neither platform
- `source`: which of those files `install` uses
- `pairing`: `sha1`, `fingerprint`, `size`, `manual`, `none` (looked up, no counterpart) or
  `pending` (not looked up yet)

Storing `pairing` keeps an unproven match visible instead of silently trusting it.

### Commands

| Command | Purpose |
|---|---|
| `init`, `import <zip/mrpack/packwiz>` | Start a pack |
| `search <query>` | ModDex search, preset to the pack's version and loader |
| `add`, `rm`, `update [--check]`, `pin` | Manage mods; accepts slug, ID or URL |
| `ls`, `info <mod>`, `why <mod>` | Inspect; rating, disclosures, dependency path |
| `install [git-url or folder] [--to] [--ref] [--side] [--frozen]` | Install or update an instance or server |
| `run server [--check] [--accept-eula]` | Planned. Install, then start a local test server; `--check` is for CI |
| `launcher list/link/create` | Planned. Find, choose or make an instance in Prism, Pandora or cmd-launcher |
| `play [--world] [--server]` | Planned. Install into the linked instance and start it |
| `capture [path]` | Copy configs changed in-game back into the pack |
| `pair [mod]` | Find or confirm the counterpart file; retry `pending` entries |
| `audit` | Delisted, archived, incompatible, unpaired, telemetry or AI disclosures |
| `export modrinth/curseforge/server` | Build outputs |
| `diff [git-ref]` | Compare locks, Markdown changelog output |
| `config set/get/list/path` | Your own settings |

All commands support `--json`, `--yes` and useful exit codes.

### Layout

Commands are in `internal/cli/`, one function per command in `internal/app/`, and `cmd/packdex/` only
starts them. [IMPLEMENTATION.md](IMPLEMENTATION.md#packages) has the package list and interfaces.

A `Platform` (Modrinth, CurseForge, GitHub) supplies files that can be verified. ModDex is **not** a
`Platform`, because it cannot supply a verified download. It sits behind a `Catalog` interface (search,
lookup, counterpart, info) with two implementations: `moddex`, and `direct`, which is built from the
Modrinth and CurseForge platforms.

The API clients, HTTP rules and downloads are our own code, on the standard library's `net/http`.
Cobra and a TOML library are the main dependencies. The ModDex client is hand-written too: about eight
endpoints are needed, and the spec is 430 KB of OpenAPI 3.1.

### `packdex add sodium`

1. ModDex lookup gives the ModDex, Modrinth and CurseForge IDs. `ambiguous` prompts the user.
2. The Modrinth API picks the version and returns URL, sha1, sha512 and version-level deps.
3. ModDex lists CurseForge files for that version and loader; pair by size, with tie-breaks.
4. With a CurseForge key, confirm the pair by sha1. Without one, record `pairing: size`.
5. Repeat for required dependencies, detect conflicts, then write both files atomically.

If ModDex is down or lacks the project, the `direct` catalog takes over (below). `install`
never calls ModDex.

### Fallback when ModDex is unavailable

**Rule: ModDex improves results but is never required.** Every command except the
ModDex-only details of `info` and `audit` must work without it.

| Function | With ModDex | Fallback |
|---|---|---|
| Search | ModDex | Modrinth search, plus CurseForge search if a key is set; merged and labelled by source |
| Slug, ID or URL lookup | ModDex | The platform named by the URL or prefix (`mr:`, `cf:`); a bare slug tries `sources.prefer` in order |
| Versions, downloads, dependencies | Platform APIs | Same, no change |
| Modrinth -> CurseForge pairing | File list, by size | Fingerprint the downloaded jar and query CurseForge; exact, needs a key |
| CurseForge -> Modrinth pairing | File list, by size | Look up CurseForge's sha1 on Modrinth; exact, needs a key for the sha1 |
| Pairing with no CurseForge key | File list, by size | Not possible: record `pending` |
| Ratings, disclosures | ModDex | Omitted, shown as unavailable rather than as zero |

Never pair on slug or name alone; different mods share them.

When to fall back:

- **Fall back:** network error, timeout (5 s), 5xx, `service_unavailable`, 403, or
  `api_version_retired`.
- **429:** wait if `Retry-After` is 10 s or less, otherwise fall back.
- **401:** report the bad or expired token, then retry once without it.
- **404 or `null`:** ModDex is working but lacks the project. Fall back for that mod only.
- **`ambiguous`, `conflict`, `validation_failed`:** do not fall back. Ask the user or fix the
  request.

After two consecutive outage failures, skip ModDex for the rest of the run, so a large pack
does not wait for a timeout per mod. Print one warning on stderr and add `"degraded": true` to
`--json` output. `--catalog auto|moddex|direct` overrides the choice; `moddex` fails instead
of falling back, for CI.

`packdex pair` later resolves `pending` entries. `update` also retries them. A fallback run must
never remove or downgrade a pairing that is already in the lock.

If Modrinth or CurseForge is the one that is down, ModDex cannot replace it. `install` uses the
local cache, then the mod's other platform file if its pairing is `sha1` or `fingerprint`.
Otherwise it fails and names the mod.

### Mixed-source packs

A pack may combine mods that are only on Modrinth, only on CurseForge, on both, on GitHub, at a
plain URL, or a local jar. `source` is chosen per mod: its own setting, then `sources.prefer`.

**Dependencies across sources.** A CurseForge-only mod names its dependencies by CurseForge ID,
even when the pack already has that library from Modrinth. Before adding a dependency, match it
against the lock by:

1. platform ID, on either platform
2. counterpart ID from the catalog
3. the mod ID inside the jar (`neoforge.mods.toml`, or `mods.toml` on 1.20.1)

Step 3 works with no catalog and also catches the same mod added twice from two sources. A
duplicate mod ID is an error, because the loader would refuse or misload the pack.

**Updates** stay on the mod's current source. Switching source is explicit:
`packdex add --source curseforge <mod>`. When a paired mod updates, both files must move to the same
release. If the other platform lacks it, keep the new file and mark the pairing `none` for that
release, with a warning.

**Export:**

| Mod available from | `.mrpack` | CurseForge zip | Server pack |
|---|---|---|---|
| Both, paired | Modrinth URL | Project and file ID | Jar |
| Modrinth only | Modrinth URL | Jar in `overrides/` * | Jar |
| CurseForge only | Jar in `overrides/` * | Project and file ID | Jar * |
| GitHub | GitHub URL | Jar in `overrides/` * | Jar |
| Other URL or local jar | Jar in `overrides/` * | Jar in `overrides/` * | Jar |

\* Bundled, which redistributes the file. The license decides:

| License | Default |
|---|---|
| Recognised and allows redistribution | Bundle |
| Missing, custom or not recognised | Bundle, with a warning naming the mod |
| Recognised as forbidding it (such as All Rights Reserved) | Stop until `redistribute = true` is set for that mod |
| CurseForge reports third-party distribution is disabled | Stop, same setting |

Every export writes the bundled mods and their licenses to `bundled.md` next to the output.
`--strict` turns the warnings into errors. The platforms also review bundled files on upload,
so check their current rules before publishing.

A `pending` or `size` pairing prints a warning on export. `--strict` makes it an error.
`packdex export --check <target>` reports all of this without building anything.

### Loaders

NeoForge only in the first version, Minecraft 1.20.1 and later. NeoForge for 1.20.1 is a special
case: it has a separate Maven artifact and mods for it are often tagged only `forge`, so accept
`forge` files there and nowhere else. Loader rules live in one table so others can be added.
Importing a pack for another loader fails with a clear message.

### Testing a pack

Planned; neither command exists yet. Two commands cover the loop from an edit to a running game:

- **`packdex run server`** needs no Minecraft account. It finds the right Java, installs NeoForge into
  `run/server` and starts it. With `--check` it uses a fresh `run/check` folder and stops once the server
  is ready, so CI can catch missing dependencies, duplicate mods and server crashes. It does not catch
  client-only problems.
- **`packdex play`** installs into a launcher's instance and starts the real game.

`play` supports **Prism** first, then **Pandora** and **cmd-launcher**. packdex drives these programs and
does not replace them: they own the account, Java and the game. An instance made by `launcher create`
gets the pack's versions and is kept in step; one you link yourself is never reconfigured. The exact
rules are in [SPEC.md](SPEC.md) sections 4.4 and 4.5.

### Installing and updating servers

`packdex install <git-url or folder> --side server` works for the first install and every update.

- **Target:** the current folder, also when the source is a local pack folder. See "Pack folder"
  for its layout. `--to` names another folder.
- **Update:** a folder installed from Git or a folder can run `install` with no argument. The
  origin and ref recorded in `state.json` are used. Credentials are never recorded, so a URL that
  carried them has to be given again.
- **Sources other than your own pack** are installed exactly as locked, as with `--frozen`.
- **Git:** use the system `git`, with `--ref` for a tag, branch or commit. The commit is recorded.
  Private repos use the server's existing Git credentials.
- **State:** `.packdex/state.json` records every file installed and its hash.
- **Safe updates:** download and verify everything first, then swap files in. A failed download
  leaves the server unchanged. Only files listed in the state are ever removed.
- **Edited configs:** if an override changed locally since the last install, keep it, write the new
  one beside it as `.new`, and warn. `--overwrite` replaces it.
- **Keys:** a paired mod is downloaded from Modrinth, so most servers need no CurseForge key.
  CurseForge-only mods need a key on the server or a manually supplied jar.
- **Not included:** installing NeoForge itself or restarting the server. The command reports a
  loader version mismatch. Only `run server`, for local testing, will install NeoForge.

Players get updates through the exported packs on Modrinth and CurseForge.

## 4. Constraints

- **Rate limits:** 60 requests/min without a token (30 for searches), 300 with one. Obey
  `Retry-After`. Support `MODDEX_TOKEN`; tokens expire after 90 days.
- **Pairing cost:** batch lookup takes 100 values but returns no counterpart platform IDs, so
  pairing needs about two calls per mod. A fresh 200-mod import is ~400 calls: about 7 minutes
  without a token, under 2 with one. Cache IDs in the lock and make it resumable.
- **Caching:** 5-minute `max-age` with ETags. Send `X-Client: packdex/<version>`.
- **ModDex terms:** the API docs say personal and non-commercial use only, credit ModDex next
  to ratings ("Reviews from ModDex", linked), and remove stored content within 7 days of its
  removal. Do not store ratings or reviews in the lock. I could not open the full terms page
  (Cloudflare check), so read it before release.
- **CurseForge terms:** keys are non-transferable and may not be shared. Users should supply
  `CURSEFORGE_API_KEY`. The terms also have clauses on caching data and competing products;
  read them before release.
- **Blocked CurseForge downloads:** some authors disable third-party downloads. Print the page
  link and accept a manually downloaded file. Do not guess CDN URLs.
- **Modrinth export:** needs sha1 and sha512, and only allows Modrinth, GitHub and GitLab
  download hosts. Never put CurseForge URLs in it.
- **Safety:** reject `..`, absolute and drive paths on import and install.

## 5. Milestones

Milestones 1 to 5 make up the first public version. Each one ends in something usable. The status of
each task, and what comes next, is in [IMPLEMENTATION.md](IMPLEMENTATION.md#2-tasks).

0. **Checks:** rerun the 20-mod test on ~200 less popular NeoForge mods and confirm size matches by
   sha1, which needs a CurseForge key. Settle the license of the template code. *Done when* the license
   is settled and the error rate is known; if equal-size matches are often wrong, keyless CurseForge
   export becomes opt-in.
1. **Import:** manifest, lock, Modrinth and CurseForge platforms, `import` for `.mrpack`, CurseForge
   zip and packwiz, `ls`, local `install` into `run/`, `capture`, `run server`, and `play` with Prism,
   Pandora and cmd-launcher. *Done when* one real pack of each format imports, passes
   `run server --check` and launches with `play`.
2. **Catalog and pairing:** `direct` then `moddex`, with fallback; `search`, `info`, `pair`.
   *Done when* tests pass with ModDex up, down, slow and rate-limited.
3. **Exports:** `.mrpack`, CurseForge zip, server pack, bundling and license rules, `--check`.
   *Done when* a mixed-source pack exports to both sites with ModDex blocked, and both launch.
4. **Editing:** `add`, `rm`, `update`, `pin`, `why`, `diff`, cross-source dependencies, GitHub,
   URL and local sources.
   *Done when* a pack can be maintained for a full update cycle without hand-editing the lock.
5. **Servers and release:** `install` from Git, safe updates, `audit`, completions, GoReleaser
   binaries, docs, terms review.
   *Done when* a server survives an update, an interrupted update and an edited config.

Later, if wanted: Fabric, Forge and Quilt; packwiz export; Pakku import; forks; `run client` without a
launcher; updates for players when a launcher starts; a TUI. Until then bare `packdex` prints help.

**Tests:** recorded HTTP fixtures per API, table tests for the resolver, golden files for
exports (including every cell of the export table), a fake ModDex that returns each failure in
the fallback list, fuzzing for path checks, and a nightly live check of the API contracts.

## 6. Decisions

| Topic | Decision |
|---|---|
| Audience | Public open source, non-commercial |
| Name | `packdex` |
| License | MIT intended, **unresolved**: see below |
| Base | Started from a Go CLI template; its demo has been removed. Module `github.com/rigerc/packdex` |
| Go | 1.27.5, for standard library security fixes |
| Format | Own manifest and lock, with packwiz import |
| API clients | Our own Modrinth, CurseForge, GitHub, HTTP and download code: it is written and tested, and the libraries looked at are young or incomplete |
| CurseForge key | Each user's own, optional |
| Build order | Import, then exports |
| Updates | Own `install` command, from Git or a local folder; no packwiz-installer support |
| Bundling | Automatic if the license allows; bundle and warn if it is missing or custom |
| Launchers | Drive Prism, Pandora and cmd-launcher. Since 2026-12-31 also a launcher of our own, for offline play and without sign-in: [PLAN-desktop.md](PLAN-desktop.md) (planned) |
| Loaders | NeoForge only at first |
| Releases | GoReleaser, with publishing off until the license and terms are settled |

**License.** One of the templates, `imdevan/go-cli-template`, has no upstream license. The repository's
[LICENSE](../LICENSE) already claims MIT, which is only right once its author permits it or the files
taken from it are replaced. [IMPLEMENTATION.md](IMPLEMENTATION.md#m0-checks) lists those files.

Still open: whether that author will license the template, and whether ModDex objects to the `packdex`
name or to an MIT tool whose users could be commercial. Ask both before release.

## Sources

- ModDex: <https://moddex.gg/api/docs>, <https://moddex.gg/api/docs.openapi>
- packwiz: <https://github.com/packwiz/packwiz>
- Pakku: <https://github.com/juraj-hrivnak/Pakku>
- `.mrpack`: <https://support.modrinth.com/en/articles/8802351-modrinth-modpack-format-mrpack>
- CurseForge API terms: <https://support.curseforge.com/en/support/solutions/articles/9000207405-curse-forge-3rd-party-api-terms-and-conditions>
