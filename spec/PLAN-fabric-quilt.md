# Fabric and Quilt support: plan

Exact formats: [SPEC.md](SPEC.md). Tasks: [IMPLEMENTATION.md](IMPLEMENTATION.md). Where they differ
from this document, they win. Status: done, except the checks by hand in section 5 that section 7 lists. Researched 2026-12-30 against the live
Fabric and Quilt meta services, Modrinth, Prism's metadata and the launchers' sources, and by running
real Minecraft 1.21.1 servers with Fabric Loader 0.20.1 and Quilt Loader 0.30.2.

## 1. Goal

A pack can name `fabric` or `quilt` in `[loader]`, and every command works for it as it does for
NeoForge. Fabric ships first and is useful alone; Quilt is mostly Fabric plus a few rules.

Not in scope: Forge, vanilla packs, packs for several loaders at once, and a command that moves a pack
from one loader to another.

## 2. What was found

`internal/loader` already has a registry, file tags, a line check and a server-install description, and
both platform clients know the `fabric` and `quilt` tags. The rest still assumes NeoForge.

| Subject | Fabric | Quilt |
|---|---|---|
| Version list | `meta.fabricmc.net/v2/versions/loader`; only the newest release has `stable: true` | `meta.quiltmc.org/v3/versions/loader`; no flag, `-beta.N` marks betas; the per-Minecraft list is unsorted |
| Belongs to a Minecraft version | No: every loader version is offered for every game version | The same |
| Unknown Minecraft version | HTTP 400 with `[]` | HTTP 404 |
| Installer | `fabric-installer-2.0.1.jar`, with a `.sha512` | `quilt-installer-0.15.1.jar`, with a `.sha512` |
| Install command | `server -dir D -mcversion M -loader L -downloadMinecraft` | `install server M L --install-dir=D --download-server` |
| Start | `-jar fabric-server-launch.jar` | `-jar quilt-server-launch.jar` |
| Failed mods | Exit 1, **no crash report**, reasons on the console | Exit 1, crash report with `-- Error N --` blocks |
| `.mrpack` dependency | `fabric-loader` | `quilt-loader` |
| CurseForge loader ID | `fabric-<version>` | `quilt-<version>` |
| packwiz key | `fabric` | `quilt` |
| Prism component | `net.fabricmc.fabric-loader` | `org.quiltmc.quilt-loader` |
| cmd-launcher | `fabric` | `quilt` |
| Pandora | `fabric` | **Not supported; it reads an unknown loader as vanilla** |

Four findings shape the plan:

1. **The ready line differs.** Both log `[23:58:19] [Server thread/INFO]: Done (0.616s)! For help, type "help"`.
   `readyLine` in `internal/server/process.go` requires `[minecraft/DedicatedServer]`, so every healthy
   Fabric server would time out.
2. **A failed start hangs.** On this desktop both loaders kept running after a mod error, despite `--nogui`.
   With `-Djava.awt.headless=true` they exit 1 after 2 seconds. Without it, `--check` would wait 5 minutes.
3. **The jar decides differently per loader.** One jar can hold `fabric.mod.json` and `neoforge.mods.toml`.
   `jar.Read` does not know the pack's loader, always prefers NeoForge, and records a Fabric mod under the
   ID that Sinytra Connector gives it (`-` becomes `_`), which is wrong in a Fabric pack.
4. **Quilt runs Fabric mods.** 59 of the 100 most downloaded Fabric mods for 1.21.1 also carry the `quilt`
   tag, and Quilt's own library (QSL) stops at 1.21. A Quilt pack that only took `quilt` files would be
   unusable, starting with Fabric API.

## 3. Decisions

**D1. Names are `fabric` and `quilt`; formats stay 1.** An older packdex already refuses them with
`must be "neoforge"`. Requirement ranges in a lock use the syntax of that lock's loader, so an old
version never misreads them.

**D2. Loader facts live in `internal/loader`.** The interface grows by what callers need, and callers stop
naming NeoForge:

- version listing, latest and fallback, and which Minecraft versions have a release
- version order and range syntax for mods
- the mod IDs that stand for the loader (`fabricloader`; `quilt_loader`) and those always present
  (`java`, `mixinextras`)
- the export name (`fabric-loader`)
- server install and launch arguments, files to keep, ready line and failure reader

`model.LoaderLine` and `CheckLoaderVersion` move behind the NeoForge loader. Launcher identifiers stay in
the launcher adapters, as the package comment asks.

**D3. Loader versions of Fabric and Quilt are checked for shape only.** There is no line to check. `init`
picks Fabric's `stable` version and Quilt's highest version without a suffix. The built-in fallback is one
version per loader.

**D4. `init --loader neoforge|fabric|quilt`, default `neoforge`.** The terminal form asks for it before the
Minecraft version, since that decides which versions are offered. Scripts keep working.

**D5. Quilt accepts `quilt` files, then `fabric` files.** This is the rule 1.20.1 already has for `neoforge`
and `forge`. Its cost is also the same: an old `quilt` file goes before a newer `fabric` one.
Search must use the same list; Modrinth and CurseForge search only pass the pack's own loader today.

**D6. `jar.Read` takes the loader.** NeoForge reads what it reads now. Fabric reads `fabric.mod.json`; Quilt
reads `quilt.mod.json`, else `fabric.mod.json`. Details:

- Mod IDs are kept as written. The Connector rule stays for NeoForge packs only.
- `depends` becomes `requirements`. A list of ranges means "any of them" and is stored as one range joined
  with ` || `, because the lock's own list means "all of them".
- `environment` gives the requirement's side. Sodium is `client`, so its needs must not be reported for a server.
- Nested jars come from `jars[].file`. Fabric API has 49 of them, and other mods depend on their IDs.
- `provides` counts as a nested mod: it satisfies requirements, but does not trigger the hard error for two
  entries with the same mod ID.
- `breaks` is not checked, as with NeoForge's `incompatible` today.
- Metadata that strict JSON rejects makes the jar unread with a warning, as broken TOML does.

**D7. Fabric and Quilt ranges get their own parser and version order.** Forms: `*`, `>=1.2`, `<2-`, `~1.2`,
`^1.2`, `1.2.x`, several with spaces (all must hold), and ` || `. Fabric API's own range,
`>=1.21- <1.21.2-`, is a test case. Loader rules decide, not Maven's. An unreadable range warns and is not
checked.

**D8. For Quilt, a `fabricloader` range is not checked.** Quilt Loader 0.30.2 presents itself as Fabric Loader
0.19.5, and that number is only inside its jar. Comparing with Quilt's own version would reject nearly every
mod. `quilt_loader` ranges are checked.

**D9. An entry for QSL satisfies a dependency on Fabric API.** QSL contains its own copy, and both together
conflict. Without QSL in the pack, Fabric API is added as usual. packdex never swaps one for the other.

**D10. The server is installed by the official installer, at a pinned version.** This fits the existing
download, `.sha512` check and cache. The version is a constant that we raise by hand. Differences to handle:

- `ServerSpec` gets install and launch arguments instead of assuming `--install-server` and `@args`.
- The launch jar has the same name for every version, so the marker moves to one file that names the
  loader, its version and Minecraft. A marker per version would call a downgrade "already installed".
- `--check` empties its folder except `libraries/`. It must also keep the launch jar, `server.jar`
  (51 MB) and `versions/`, or each run downloads the game again.
- The JVM gets `-Djava.awt.headless=true` for these two loaders.
- Fabric's reasons are read from the console between `More details:` and the stack trace. They are collected
  while the server runs, since only the last 40 lines are kept.

**D11. Launchers carry the loader name.** `Instance` and `Spec` get `Loader`. `play` compares it as well, or an
instance with the wrong loader passes when versions happen to match. When Prism's loader changes, the old
component is removed, since Prism declares them as conflicting. Pandora with a Quilt pack is a usage
error that names the other two launchers.

**D12. Import takes a pack that names exactly one supported loader.** Two loaders are an error. JSON results that
have `loader_version` also get `loader`; nothing is renamed or removed.

## 4. Steps

Each step is one commit that passes `just check`; all are in one pull request. Fabric is not in `loader.All()` until step 4, so
nothing half-done can be used.

| # | Step | Size | Main files | Done when |
|---|---|---|---|---|
| 1 | Remove NeoForge assumptions, no change in behaviour | L | `loader`, `model/path.go`, `jar`, `resolve/mods.go`, `resolve/resolver.go`, `server`, `launcher/*`, `site`, `pkgio` | Golden files are unchanged; tests change only for new parameters and fields |
| 2 | Fabric metadata, ranges and version order | M | `jar`, `loader` | Tests with real metadata from Sodium and Fabric API; new fuzz targets for ranges and JSON |
| 3 | Fabric server: install, start, ready, failure | M | `loader`, `server`, `app/run.go`, `app/runfolder.go` | Fake-process tests; by hand, one good and one failing server |
| 4 | Switch Fabric on: version client, `init`, `update`, `diff`, search, import, export, launchers, schemas, and the texts in `cli` that need the new `loader` field | L | `loader/client.go`, `app`, `cli`, `pkgio`, `launcher/*`, `platform/*`, `spec/schemas` | `optimizationn`, the Fabric pack that the tests now reject, imports with a golden file and exports again |
| 5 | Quilt: file tags, `quilt.mod.json`, D8, D9, server, Prism, Pandora refusal | M | as above | The same tests for Quilt, plus a pack that mixes `quilt` and `fabric` files |
| 6 | Release check | S | `docs`, `tests/live` | Section 5 is done by hand; live tests read both version lists |

SPEC, schemas, `docs/`, README and `just skill` change in the step that changes the behaviour, not at the
end. README's "NeoForge only", the workspace README and the skill description in `scripts/skill.sh` change in
steps 4 and 5.

## 5. Checks before release

- One pack per loader for 1.20.1, 1.21.1 and 26.3: `init`, `add`, `run server --check`, export, `play` in Prism.
  From 26.1 on Quilt lists no intermediary mappings, so that line may install differently.
- `audit` on a real pack of 80 or more Fabric mods reports no false `mod_missing` or `mod_version`.
- A Fabric and a Quilt export open in the Modrinth App and the CurseForge App.

## 6. Risks

| Risk | Handling |
|---|---|
| False "missing mod" warnings, which also stop `play` | The 80-mod check above; anything unreadable is accepted |
| Step 1 changes NeoForge behaviour by accident | It is a separate commit with no edited golden files |
| The CurseForge loader IDs and search by several loaders are unconfirmed: no API key was at hand | Verify against a downloaded pack and the live API in steps 4 and 5 |
| A pinned installer stops working for a new Minecraft version | Its version is one constant; a live test compares it with the published list |
| Quilt sees little use | It is step 5 alone and can be dropped without touching Fabric |

## 7. As built

Decided: Quilt ships too, and `init` keeps `neoforge` as its default.

- **Real packs.** 638 jars of Cobbleverse (1.21.1), Prominence II (1.20.1) and Fabulously Optimized (26.4.1) were all
  read, as Fabric and as Quilt. The only report was right: a mod needs FTB Quests, which that pack leaves to the user.
- **Any copy counts.** That test first gave a false alarm. NeoForge starts the newest copy of a mod, but Fabric and
  Quilt solve for copies that fit together, so for them any copy that fits is enough.
- **Servers.** Real servers with Fabric API started, got ready and stopped: Fabric for 1.20.1, 1.21.1 and 26.1, Quilt for
  1.20.1 and 1.21.1. A mod with a missing dependency was reported by name within seconds.
- **`provides`** is kept with the nested mods, so that two entries that provide the same ID are only a problem for the
  loader, not a hard error.
- **Changing the loader** in `packdex.toml` by hand resolves every entry again and reads each jar again.
- **Search** for a NeoForge 1.20.1 pack now finds projects that are only tagged `forge`, as adding them already did.

Not checked by hand yet: `play` in Prism and cmd-launcher with these loaders, exports in the Modrinth App and the
CurseForge App, CurseForge search and loader IDs (no API key was at hand), and a Quilt server for 26.x.
