# Default options for packs: plan

Status: steps 1 to 3 are built; step 4 needs a person. Researched 2026-12-31. [SPEC.md](SPEC.md) wins where it differs.

A pack maker wants to choose starting values for game settings and key bindings. Players may change them, and an update
of the pack must not undo that. The source is a plain `files/client/options.txt`, in Minecraft's own format, with only the
lines the pack cares about:

```
version:3955
guiScale:3
key_key.jei.toggleOverlay:key.keyboard.unknown
```

## 1. What happened before

`files/client/options.txt` already worked for a first install. The gaps come after that:

| Case | Before | Wanted |
|---|---|---|
| First install | Written | Same |
| The pack changes its defaults | The game rewrites `options.txt`, so it always counts as edited: the pack's file becomes `options.txt.new`, which nobody reads | Settings the player does not have yet are added |
| The player deletes `options.txt` to start over | Not written again, since it is in the state | The pack's defaults come back |
| `packdex capture options.txt`, new file | Goes to `files/common/`, with all lines, including `lastServer` | `files/client/`, without private and machine lines |
| Exported pack, updated in a launcher | May replace the player's file (section 2) | Safe if the pack has a mod for it, else a warning |

## 2. Findings

**The game** (bytecode of the 26.1.2 client; the fixers were also run)

- A file with only some lines is fine: what is missing gets the default of the game or mod, and the game writes the full
  file when it saves. Each line is `key:value`, split at the first `:`.
- **`version` matters.** It is the data version, such as 3955 for 1.21.1. Without it the game assumes 0 and runs every old
  fixer. With any `key_` line that ends in a `NumberFormatException` on `key.keyboard.space`, and the game then ignores the
  *whole* file. Without `key_` lines it loads, but the fixers change other settings.
- An older `version` is fine. Bindings from 1.20.1 (3465) came through unchanged, also with a modifier
  (`key.keyboard.x:CONTROL`, as NeoForge writes them).

**Launchers**, when a player updates an exported pack

| Launcher | `options.txt` in the overrides | Evidence |
|---|---|---|
| Prism | Deletes every override of the old version, then writes the new ones: the player's settings are lost | Source, and open issues [#1501](https://github.com/PrismLauncher/PrismLauncher/issues/1501), [#1278](https://github.com/PrismLauncher/PrismLauncher/issues/1278) |
| Modrinth App, 0.20.0 (2026-09) or newer | The pack's file becomes the base, then settings the player chose to sync are put back. Without a file in the pack, the player's file is kept | Source, [changelog](https://modrinth.com/news/changelog) |
| CurseForge app | Unknown | |

**Mods that apply defaults** in the game, only when `options.txt` is missing

| Mod | Loaders, versions on Modrinth | Files | Mod ID |
|---|---|---|---|
| [YOSBR](https://modrinth.com/mod/yosbr) | Fabric, Quilt; to 26.3 | `config/yosbr/options.txt` | `yosbr` |
| [yosbr-neo](https://modrinth.com/mod/yosbr-neo) | NeoForge; 1.21 to 26.1.1 | The same | `yosbr` |
| [Default Options](https://modrinth.com/mod/default-options) | NeoForge, Fabric, Forge; 1.18 to 26.4.1. Needs Balm | `config/defaultoptions/options.txt` without `key_` lines, and `keybindings.txt` with them | `defaultoptions` |

Default Options also gives its bindings to keys that the player's file does not have yet, so new mods in an update are covered.
The Modrinth App reads all these files itself.

## 3. Decisions

D1. **`files/client/options.txt` is the only source.** No table in `packdex.toml`: it would be a second way to write the
same thing, and need a new `format`. No file format changes at all.

D2. **An install adds, and never changes.** Lines the player's file lacks are appended; every existing byte stays. The game
writes all settings it knows, so a missing key means a new mod or a new game version, which is exactly when a default is
wanted. The price: a default that the pack changes later does not reach players who already have the key. Telling "never
touched" from "chosen" needs the old template in the state (`state_version` 2), and can follow if someone needs it.

D3. **No mod is needed for packs that packdex installs**, and none is added by itself. Only exports depend on other
launchers, and there packdex uses the mod that the pack already has.

D4. **Warn, do not guess.** packdex does not make up a missing `version`: there is no simple source for the number, and
`capture` takes the real one from the game.

D5. **No new command.** `install`, `capture` and `export` are enough, and the file is easy to edit by hand.

## 4. Behaviour

### 4.1 Install (client only, game path `options.txt`)

| Situation | Action |
|---|---|
| Not on disk | Write N, also when it is in the state |
| D = N, or D = S | As in SPEC 4.3 |
| D differs, N = S | Leave |
| D differs, N differs from S or there is no state | New op `merge`: append the missing lines. Nothing missing: leave |
| `--overwrite` | As now: move D to the backup, write N |
| No longer in the pack | As now, but without the `kept_unwanted` warning, which would always appear |

- `version` is never added, except when the player's file has none. Then the pack's goes in, or added `key_` lines would
  make the game drop the file.
- If both files have a `version` and they differ, only `key_` lines are added: the game would not convert other values.
- The state records N, as for a kept file, so the same change is not merged twice. The old file goes to `.packdex/backup/`.
- New warning `options_no_version`: the pack's file has `key_` lines but no `version`. The hint is `packdex capture options.txt`.

### 4.2 Capture

- A new `options.txt` goes to `files/client/`.
- Never captured: `lastServer`, and what belongs to one computer or player, such as `soundDevice`, `fullscreenResolution`,
  `overrideWidth`, `overrideHeight`, `glDebugVerbosity`, `joinedFirstServer`, `tutorialStep`, `onboardAccessibility`,
  `skipMultiplayerWarning`, `preferredGraphicsBackend`, `preferDXGIPresent` and `telemetryOptInExtra`. Writing them by hand stays possible.
- **If the pack has a file, only the keys in it are refreshed**, plus `version`. Otherwise a list of five lines would become one
  of 400. The file counts as changed only if one of those keys differs.
- `--option <glob>`, repeatable, adds matching keys: `packdex capture options.txt --option 'key_key.jei.*'`. Without a file in
  the pack it limits what is taken; the path may be left out; without the flag everything but the list above is.

### 4.3 Export (`modrinth` and `curseforge`)

The mod is recognised by its ID in the lock (`mods`) or its Modrinth project, if it is on for the client and not optional.

| The pack has | `options.txt` goes to |
|---|---|
| `yosbr` | `config/yosbr/options.txt` |
| `defaultoptions` | `config/defaultoptions/options.txt` and, for `key_` lines, `keybindings.txt` |
| Both | As for `defaultoptions` |
| Neither | The root as now, with the warning `options_replaced`, which names the mod to add: `yosbr` for Fabric and Quilt, `default-options` for NeoForge |
| Its own file at that path in `files/` | Both stay where they are, with the same warning |

- `--strict` fails on the new warning. That is what it is for, but it can stop the CI of an existing pack.
- The first update after a pack moves away from a root `options.txt` still deletes the player's file in Prism, since the old version
  lists it. The docs should say so.
- The server zip does not change.

## 5. Steps

One pull request each, in this order. 2 and 3 do not depend on each other.

| # | Work | Size | Where |
|---|---|---|---|
| 1 | Package for the format, and merge on install | M | `internal/gameopts` (new), `internal/install`: `plan.go`, `install.go` |
| 2 | Capture | M | `internal/install/capture.go`, `internal/app/capture.go`, `internal/cli/capture.go` |
| 3 | Export | S | `internal/pkgio`: `export.go`, `build.go` |
| 4 | Try it in the launchers | S | Needs a person |

**1.** `internal/gameopts` works on bytes, with no I/O: parse, missing lines, filter, split off keys. Reading the player's file happens
in `plan()`, so that `PlanInstall` still reads nothing; the merged bytes travel in the action, and `stageOne` takes them instead of
a file. The transaction, `unchanged()` and undo need no change. Add the package to `COVERED_PACKAGES`.

**Tests.** The table in 4.1; line endings (CRLF files exist) and a last line without one; a value with `:`; a file without
`version`; `--dry-run`; a crash at each step of a merge; a second install that changes nothing. `TestCapture` uses `a` and `b`
as content of `options.txt` and needs real lines. For exports, golden file lists for each row of 4.3. A fuzz target checks
that a merge keeps the player's bytes as its start.

**Docs.** SPEC 4.1, 4.3, 6.1 and 6.2; `install`, `capture`, `export` and a new guide "Default options"; `just skill`.

**4.** Update an exported pack with changed settings in Prism, the Modrinth App and the CurseForge app, with and without the mod, and
fill in section 2. Check a binding with a modifier on NeoForge through Default Options.

## 6. Not included

- `servers.dat`, `optionsof.txt`, `config/iris.properties` and other configs. They keep the rules of SPEC 4.3.
- Keeping the file name in `resourcePacks` up to date when a resource pack is updated. A template that names
  `file/<name>.zip` breaks on every update of that pack, so the guide should warn about it.
- Forcing a value on players. That is the opposite of a default.
