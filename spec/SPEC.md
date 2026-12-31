# packdex format specification

Version 1, draft of 2026-12-29. This document is the authority for file formats; [PLAN.md](PLAN.md)
holds the reasoning and [IMPLEMENTATION.md](IMPLEMENTATION.md) the build order.

MUST, SHOULD and MAY have their usual RFC 2119 meanings.

| File | Format | Written by | In Git | Schema |
|---|---|---|---|---|
| `packdex.toml` | TOML 1.0 | People, `add`, `rm`, `pin`, `java set` | Yes | [manifest](schemas/manifest.schema.json) |
| `packdex.lock` | JSON | Tool only | Yes | [lock](schemas/lock.schema.json) |
| `.packdex/local.toml` | TOML | Tool or people | No | [local](schemas/local.schema.json) |
| `<game>/.packdex/state.json` | JSON | Tool only | No | [state](schemas/state.schema.json) |
| `<user config>/packdex/config.toml` (section 7) | TOML | People, `config set` | No | [config](schemas/config.schema.json) |

Schemas are JSON Schema draft-07. TOML files are validated as their JSON equivalent. Schemas cover
shape only; rules marked **[code]** need program checks. Complete examples are in
[examples/](examples/).

## 1. Common rules

### 1.1 Keys

Every mod, resource pack and shader has a **key**: `^[a-z0-9][a-z0-9_-]{0,63}$`.

- A key MUST be unique across `[mods]`, `[resourcepacks]` and `[shaders]`. **[code]**
- `add` derives it from the slug: lowercase, each run of other characters becomes `-`, trim `-`
  and a leading `_`,
  cut to 64. If it is taken, append `-2`, `-3`.
- Keys are stable. A project renaming its slug does not change the key.
- With no `modrinth` or `curseforge` field, the key is used as the slug on that platform.

### 1.2 Paths

All stored paths are relative and use `/`. A path MUST NOT:

- be absolute, or contain `.` or `..` segments, `//`, `\`, a drive letter or control characters
- **[code]** contain any of `: * ? " < > |`, or be longer than 400 characters
- **[code]** contain a segment ending in a dot or space, or a Windows reserved name (`CON`, `NUL`, `COM1`...)
- **[code]** match another installed path when compared case-insensitively
- **[code]** begin with `.packdex/`
- **[code]** pass through a symlink that leaves the target folder

`run/`, `run/<side>`, `dist/` and `website/` MUST NOT be links when packdex chooses them itself, since Git can store
links and a cloned pack could send the output elsewhere. A folder named with `--to` or `--output` may be one. **[code]**

These apply to every path from the manifest, lock, imported archives and platform APIs. A violation
is an error, never a silent skip.

### 1.3 Hashes

Lowercase hex. `sha512` is the integrity hash. `sha1` is used for matching and for `.mrpack`.
`fingerprint` is CurseForge's 32-bit MurmurHash2 (seed 1) over the file without bytes 9, 10, 13
and 32; it is for matching only and MUST NOT be used as an integrity check.

### 1.4 Sides and folders

| Type | Table | Folder |
|---|---|---|
| `mod` | `[mods]` | `mods/` |
| `resourcepack` | `[resourcepacks]` | `resourcepacks/` |
| `shader` | `[shaders]` | `shaderpacks/` |

**Effective side** = manifest `side` if set, else lock `side`, where `server_mods_on_client` turns
`server` into `both`. Resource packs and shaders default to
`client`. An entry is installed on a side when its effective side is that side or `both`.

## 2. `packdex.toml`

```toml
format = 1
name = "My Pack"
version = "0.1.0"
minecraft = "1.21.1"

[loader]
name = "neoforge"
version = "21.1.269"

[mods]
sodium = {}
jei = { pin = "19.76.1.484" }
```

### 2.1 Top level

| Field | Type | Required | Default | Notes |
|---|---|---|---|---|
| `format` | integer | yes | | `1`, `2` for `accept_minecraft`, or `3` for `java` |
| `name`, `version` | string | yes | | Version is free text; used in export names |
| `minecraft` | string | yes | | Exact release, 1.20.1 or later **[code]** |
| `accept_minecraft` | list | no | empty | Other Minecraft versions whose files will do (5.1), most preferred first. Needs `format = 2` or newer. Any release number, but not `minecraft` or one twice **[code]** |
| `loader.name`, `loader.version` | string | yes | | Name is `neoforge`, `fabric` or `quilt` **[code]** |
| `summary`, `authors`, `license` | | no | | Pack metadata |
| `server_mods_on_client` | boolean | no | `false` | Entries detected as `server` count as `both`, since a singleplayer world runs the server inside the client. An entry's own `side` wins. Does not make the lock stale **[code]** |
| `targets` | list | no | both platforms | What `export` and warnings consider |
| `sources.prefer` | list | no | `["modrinth", "curseforge"]` | Order tried for new entries |
| `java.client`, `java.server` | table | no | empty | Recommended memory and JVM flags (2.4). Needs `format = 3`. Does not make the lock stale |
| `mods`, `resourcepacks`, `shaders` | table | no | empty | Key to entry |

For NeoForge on Minecraft 1.20.1, `loader.version` omits the prefix: `47.1.106`, not `1.20.1-47.1.106`. A
NeoForge version must belong to the Minecraft version's NeoForge line: `47.1.x` for 1.20.1, `<minor>.<patch>.x`
for 1.20.2 to 1.21.11 (`21.1.269` for 1.21.1), and the full Minecraft version plus a build from 26.1
on (`26.1.2.x` for 26.1.2, `26.1.0.x` for 26.1). A lock that breaks this rule can still be read, so
that correcting `packdex.toml` makes it stale and re-resolves it instead of losing its entries. A `-beta` or
`+...` suffix is allowed. Fabric and Quilt versions, such as `0.20.1`, run on every Minecraft version, so only their
form is checked.

`init` takes `--loader` (default `neoforge`) and picks the loader's newest release for the Minecraft version, or one
built into packdex when the list cannot be reached. The lists are the NeoForge maven's, `meta.fabricmc.net` (the
version it marks `stable`) and `meta.quiltmc.org` (the highest one that is no beta). A Minecraft version that is not in
the list is an error. With prompts allowed, `init` offers the loaders, the Minecraft releases Mojang publishes and the
loader's releases to pick from; without the lists, the Minecraft version is asked as text.

Unknown fields are errors, so a typo cannot be ignored.

### 2.2 Entry

`{}` means: newest release for this Minecraft version and loader, from the preferred source.

**Resolution fields** decide which file is chosen. Changing one makes the lock stale.

| Field | Meaning |
|---|---|
| `source` | `modrinth`, `curseforge`, `github`, `url` or `local`. Overrides `sources.prefer` |
| `modrinth`, `curseforge` | Project ID or slug, when it differs from the key |
| `pin` | Exact version number, Modrinth version ID or CurseForge file ID. MUST match exactly one file. An error with `source` `github` (use `tag`), `url` or `local` |
| `channel` | Least stable type allowed: `release` (default), `beta`, `alpha` |
| `repo`, `tag`, `asset` | GitHub. `asset` is a glob that MUST match one asset; without it the release MUST have one jar, ignoring `-sources`, `-dev` and `-javadoc` |
| `url`, `sha512` | Direct HTTPS download. Both required |
| `path` | Local file under `jars/` |
| `ignore_dependencies` | Declared dependencies to ignore, by key, slug or mod ID: they are not added, and an exact version demanded of them does not count. Declared incompatibilities still do |

**Policy fields** decide how the file is used. Changing one does not make the lock stale.

| Field | Default | Meaning |
|---|---|---|
| `side` | detected | `both`, `client`, `server` |
| `optional` | `false` | Players may turn it off |
| `default` | `true` | With `optional`: starts on |
| `redistribute` | by license | `true` always allows bundling, `false` never does (section 6.3) |

### 2.3 Editing

Commands that change this file MUST keep comments, order and formatting of everything they do not
change. New entries go at the end of their table. If a precise edit is impossible, the command fails
and prints the line to add by hand.

### 2.4 Java settings

```toml
format = 3

[java.client]
memory = "10G"
min_memory = "512M"
flags = ["-XX:+UseZGC", "-XX:+ZGenerational"]

[java.server]
memory = "8G"
```

| Field | Meaning |
|---|---|
| `memory` | Maximum heap |
| `min_memory` | Starting heap. MUST NOT be more than `memory` **[code]** |
| `flags` | List of extra JVM flags. An empty list means no flags, which differs from leaving it out |

All fields are optional. A size is a whole number and `M` or `G` in either case, from `64M` to `1024G`
**[code]**.

The same tables in `local.toml` (7.1) win field by field. Local `flags` replace the pack's list and are never
merged with it, since a merged list could select two garbage collectors. The result MUST again have
`min_memory` no higher than `memory`. **[code]**

Packs come from strangers, so `flags` is a security boundary. Only these forms are allowed, with a name of
letters and digits that starts with a letter:

- `-XX:+Name` and `-XX:-Name`
- `-XX:Name=<digits>`, optionally followed by `k`, `m` or `g` in either case

Of these, the following MUST be refused as well: **[code]**

- Heap sizes, such as `MaxHeapSize`, `MaxRAMPercentage` and `AggressiveHeap`: `memory` and `min_memory` set them.
- Options that take text, even with a number: `-XX:Flags=1` and `-XX:VMOptionsFile=1` read more options from a
  file named `1`, which a pack can put in the game folder, and those can run a program. It covers names with
  `File`, `Path`, `Command`, `Options`, `Archive` and similar parts, names that start with `On` and end with
  `Error` (such as `OnError` and `OnOutOfMemoryError`), and `AllocateHeapAt`.
- Switches that start a program (`ShowMessageBoxOnError`), load a library by its bare name (`PrintAssembly` and
  others that load `hsdis`, `UseOprofile`) or write the JDK's class archive (`DumpSharedSpaces`).

A refused flag makes the file invalid. Users can still set any flag in their launcher.

`packdex java` shows the values and where each comes from. `java set` and `java unset` change one side in
`packdex.toml`, or in `local.toml` with `--local`. `java set` raises `format` to 3 when it adds the table;
`java unset` leaves it.

### 2.5 Memory estimate

Where neither file sets `memory`, packdex estimates it for each side, in MiB, from the lock:

| Side | Estimate | At least |
|---|---|---|
| Client | 2048 + 12 for each mod + 3 for each MiB of jars + MiB of resource packs (at most 1024) + 512 with shaders | 3072 |
| Server | 1536 + 8 for each mod + 2 for each MiB of jars | 2048 |

The result is rounded up to a multiple of 512. What counts is what the side installs (4.3), including jars directly in
`files/*/mods/`. The constants are chosen by hand and not measured ([PLAN-memory.md](PLAN-memory.md)).

- The estimate MUST NOT be written to `packdex.toml` or the lock. It does not depend on the computer.
- On a computer it is used up to a limit: the total memory less the larger of 3072 and a quarter, but at least half of
  it, rounded down to a multiple of 512. The total is that of the control groups on Linux when it is lower. If the
  limit is below the estimate, the command warns with `memory_low` and goes on. An unknown total is no limit.
- `min_memory` above that raises the maximum to it.
- `launcher create` (4.4), `run server` (4.5) and the CurseForge export (6.2) use it. `play` only compares.
- `packdex memory` shows the estimate, what applies on this computer, the limit, and what the linked instance has. It
  changes nothing. A stale lock is an error.

## 3. `packdex.lock`

### 3.1 Encoding

UTF-8, LF, two-space indent, one trailing newline, object keys sorted by byte order at every level,
`<`, `>` and `&` not escaped. Absent values are omitted, never `null`. It contains no timestamps,
machine paths, ratings or whole-file hash. The same content therefore always gives the same bytes,
and two branches adding different mods usually merge cleanly.

### 3.2 Entry

| Field | Required | Meaning |
|---|---|---|
| `type`, `name`, `version` | yes | `version` is from the `source` file |
| `side` | yes | Detected side |
| `source` | yes | Which of `files` is installed |
| `files` | yes | One record per place the same release exists |
| `pairing` | yes | How the two platform files were matched (3.4) |
| `dependencies` | yes | Sorted keys of required dependencies |
| `request` | no | Resolution fields copied from the manifest. **Absent = only a dependency** |
| `minecraft` | no | The version of `accept_minecraft` that the file was taken for. Absent = the pack's version |
| `moddex_id`, `license` | no | Absent = unknown |
| `mods` | no | The jar's own mod IDs with their versions, from its loader metadata. `""` is an unknown version |
| `nested_mods` | no | The same for the jars inside it, the newest copy of each, and for the IDs that a Fabric or Quilt mod `provides`. In a NeoForge pack also for the mod of a Fabric-only jar. **Absent = the jar was not read in full**; `{}` = nothing nested |
| `requirements` | no | What the jar's loader metadata requires, by mod ID: a list of `range` (absent = any version) and `side` (`client` or `server`; absent = both). Ranges are written as the pack's loader does (5.1). `minecraft` and the loader's own IDs are checked as in 5.1, other mods as in 5.4. Absent = nothing checkable is known |

Dependents are derived from `dependencies`; they are not stored.

### 3.3 File records

| Record | Required fields | Optional |
|---|---|---|
| `modrinth` | `project_id`, `version_id`, `filename`, `size`, `sha1`, `sha512`, `url` | |
| `curseforge` | `project_id`, `file_id`, `filename`, `size` | `sha1`, `sha512`, `fingerprint`, `distribution` |
| `github` | `repo`, `tag`, `filename`, `size`, `sha512`, `url` | |
| `url` | `url`, `filename`, `size`, `sha512` | |
| `local` | `path`, `filename`, `size`, `sha512` | |

CurseForge records have no URL: it is requested in the run that downloads the file. A CurseForge record made without a
key has no hash. If `source` is `curseforge`, `sha512` MUST be present, computed from the first
verified download. **[code]**

### 3.4 Pairing

| Value | Evidence | Trust |
|---|---|---|
| `sha1` | Same sha1 on both platforms | Exact |
| `fingerprint` | Jar's fingerprint matched on CurseForge | Exact |
| `manual` | Chosen by the user with `pair` | User |
| `size` | Section 5.3 | Probable |
| `pending` | Not looked up, or ambiguous | One platform only |
| `none` | Looked up, no counterpart, or not applicable (`github`, `url`, `local`) | One platform only |

The first four require both platform records. The last two forbid having both. A lookup MAY replace a
weaker value with a stronger one. It MUST NOT weaken or remove one while the file is unchanged.

With an exact pairing, `install` downloads the other platform's file when the source is down, when it needs a
CurseForge key that is not set, and when CurseForge does not give the file to other tools. The file is checked against the
locked `sha512`, the lock does not change, and the warning `download_fallback` says why.

### 3.5 Validity and staleness

The lock is **invalid** (error) if a dependency key is missing, an entry has no `request` and nothing
depends on it, two entries that start on share a mod ID, or two entries install to the same
path. The last two apply only to entries installed on a common side. **[code]**

The lock is **stale** if any of these differ from the manifest: **[code]**

- `minecraft` or `loader`
- the set of manifest keys versus entries with a `request`
- any entry's type or resolution fields versus its `request`
- any entry's `minecraft` versus the pack's version and `accept_minecraft`. Adding a version to that list makes nothing stale

`--frozen` fails on a stale lock. Other commands re-resolve only the entries that differ.

## 4. Pack folder and game folder

### 4.1 `files/`

`files/common/`, `files/client/` and `files/server/` hold files copied as is. A path below them is
the path in the game folder. `client` or `server` replaces the same path in `common`. A file here
that has the same path as an installed entry is an error. Symlinks are an error. `.DS_Store`,
`Thumbs.db` and `.gitkeep` are ignored.

`options.txt` holds default options for players, in Minecraft's format: `key:value` lines, of which any may be left
out. A file with `key_` lines MUST have the `version` line of the game that wrote it, or the game ignores all of it; packdex warns
with `options_no_version`.

`capture` gives a client's `options.txt` its own rules. A new one goes to `files/client/` with every key but the private
ones: `lastServer` and what belongs to one computer or player. If the pack has a file, its choice of keys stays: only their
values and `version` are taken, and a new `version` alone is no difference. `--option <glob>` adds keys to that choice, or limits
what a new file gets.

### 4.2 `state.json`

Lists every file packdex installed with the hash it wrote, and where it came from
(`{"entry": key}` or `{"file": pack path}`). Git URLs are stored without credentials.

The origin of the pack is `git`, `folder` or `archive`. `install` without an argument uses it again. For an archive
(6.7) that is the absolute path of the zip, so a newer archive in the same place is an update. The archive is unpacked to a
temporary folder, which is removed again, and installed exactly as locked.

### 4.3 Install

Let **S** = hash in state, **D** = hash on disk, **N** = hash wanted now.

| Situation | Action |
|---|---|
| Not on disk, not in state | Write N |
| Not on disk, in state | Mods and other entries: write N. `files/`: write only if N differs from S, since the user removed it |
| D = N | Record it, no write |
| D = S, N differs | Replace |
| D differs from S and N, from `files/` | Keep D, write N as `<name>.new`, warn |
| D differs from S and N, from an entry | Move D to `.packdex/backup/`, write N, warn |
| In state, no longer wanted, D = S | Delete |
| In state, no longer wanted, D differs | Keep, drop from state, warn |

With no state entry, S counts as different from everything. When D is kept, state records N, so the
same warning is not repeated until the pack changes the file again. `--overwrite` replaces instead
of keeping. Files not in the state MUST NOT be deleted.

On the client, `options.txt` from `files/` differs from the table, since the game rewrites it all the time:

- Not on disk, in state: write N, also when it equals S. Removing the file is how a player starts over.
- D differs from S and N, and N from S: append the lines whose keys D lacks (`merge`), keep every byte of D, and put
  the old file in `.packdex/backup/`. There is no `.new` file. Nothing missing: leave D. If both have a `version` and
  they differ, only `key_` lines are added, since the game would not convert the rest. If D has no `version`, N's is added; if
  neither has one, `key_` lines are not.
- No longer wanted and D differs: keep it without a warning.

Order: take the lock file, download and verify everything into `.packdex/staging/`, write
`transaction.json`, apply, write `state.json`, remove the transaction. A later run that finds
`transaction.json` MUST finish or undo it first. A download failure therefore changes nothing.

Optional entries follow `default`. Per-player selection is not in format 1.

### 4.4 Launchers

`packdex play` installs the client side into a launcher's instance and asks that launcher to start it.
The launcher keeps the account, Java and the game process; packdex never handles a Minecraft sign-in.
A pack without a link, or `play --launcher packdex`, goes to packdex's own launcher below, which starts
the game without a launcher and as an offline player.

| Launcher | Data folder on Linux | Game folder in an instance | Version settings | Start |
|---|---|---|---|---|
| `prism` | `~/.local/share/PrismLauncher` | `minecraft`, or `.minecraft` if only that exists | `mmc-pack.json`: `net.minecraft`, and `net.neoforged`, `net.fabricmc.fabric-loader` or `org.quiltmc.quilt-loader` | `prismlauncher --launch <id>`, with `--world` or `--server` |
| `pandora` | `~/.local/share/PandoraLauncher` | `.minecraft` | `info_v1.json`: `minecraft_version`, `loader`, `preferred_loader_version` | `pandora_launcher --run-instance <name>`, with `--world` or `--server` |
| `cmd-launcher` | `~/.minecraft` | The instance folder itself | `instance.toml`: `game_version`, `mod_loader`, `mod_loader_version` | `cmd-launcher start <name>`, with `--world` or `--server` |

Instances are in `instances/` below the data folder. Prism's setting `InstanceDir` can move them.

`play` does this in order, and stops at the first failure without starting the game:

1. Find the launcher and instance (section 7): `--launcher`, else the pack's link. A name that is not the
   link is exit 2. With none, the pack goes to packdex's own launcher (below) when it can start it, and
   otherwise to the prompt for an instance (8.1), or exit 2 naming `packdex launcher link`.
2. Refuse if the instance is running. If the launcher cannot say, warn and continue.
3. Compare the Minecraft version, the loader and its version with the versions the pack needs. If they differ, update an
   instance that packdex created, with the launcher closed; for any other instance, stop and say what
   to change. With `--frozen`, a stale lock is refused before changing the instance.
   Then apply the client's Java settings, as described below.
4. Install as in 4.3, with the game folder as the target.
5. Check the lock as the install left it. A `mod_missing` or `mod_version` problem on the client side
   (section 5.4) stops `play` with exit 4, `conflict`: the game would only show the loader's error screen.
   `--ignore-missing-mods` turns the problems into warnings and goes on.
6. Start. `prism` and `pandora` return once the launcher has accepted the request; `cmd-launcher` stays
   in the foreground until the game ends.

**Java settings.** `launcher create` and `play` write the effective client settings of 2.4 into an instance that
packdex created, also with `--frozen`: they are not part of the lock.

| Launcher | File | `memory`, `min_memory` | `flags` |
|---|---|---|---|
| `prism` | `instance.cfg`, in `[General]` or above the first section | `OverrideMemory`, `MaxMemAlloc`, `MinMemAlloc` | `OverrideJavaArgs`, `JvmArgs` |
| `pandora` | `info_v1.json` | `memory`: `enabled`, `max`, `min` | `jvm_flags`: `enabled`, `flags` |
| `cmd-launcher` | `instance.toml`, table `[config]` | `max_memory`, `min_memory` | `java_args` |

Sizes are in MB. An override that is switched off is not set. In `cmd-launcher`, which has no switches, `0`, an
empty text and the defaults of a new instance (512 and 4096) are not set. If only one size is set, the other gets
the launcher's default, with the minimum lowered to the maximum or the maximum raised to the minimum; for Prism
the maximum is then left out.

`[launcher.java]` in `local.toml` records what packdex last wrote. Each field is decided on its own:

| The pack or `local.toml` | Record | The instance | `play` |
|---|---|---|---|
| sets it | any | has the same value | records it |
| sets it | equal to the instance | has another value | writes and records it |
| sets it | none | does not set it | writes and records it |
| sets it | any | anything else | keeps the user's value and warns, `java_kept` |
| does not set it | equal to the instance | sets it | switches it off and drops the record |
| does not set it | any | anything else | leaves it alone and drops the record |

- The user's value also stays when the pack's other size does not fit it, and when the user switched off an
  override that both sizes share.
- Without a record, a size equal to the pack's is not recorded while the other size is the user's.
- With nothing set and no record, no setting is compared.
- **Estimate.** If no memory is set, `create` writes the estimate of 2.5, unless the lock is stale or the pack has no
  mods, and records it with `estimated = true` in `[launcher]`. While the instance still has that value, `play` neither switches
  it off nor updates it, except that a higher `min_memory` raises it. The mark goes when the memory is set or was
  changed in the launcher.
- If no memory is set, `play` compares the instance's maximum with the estimate after the install and warns with
  `memory_low` when it is less. This MUST NOT change the instance. Where the instance sets none, the launcher's
  own default counts: `MaxMemAlloc` of `prismlauncher.cfg`, or 4096 for Pandora. An unknown one gives no warning.
- An instance that packdex did not create is never written. `play` and `launcher link` only warn when it differs.
  `link` never writes Java settings. Linking another instance drops the record.
- If the settings cannot be read or written, for example because Prism is open, `play` and `create` warn with
  `java_not_applied` and go on, and the record stays as it was. The record is written directly after the instance,
  so it is right when a later step fails.
- Settings of the pack and `local.toml` that do not fit together stop `play` and `create` before any change.
- Warnings MUST NOT show the instance's flags, which can hold a secret. The result has `java_settings`: the
  pack's values that the instance has, `updated`, and `removed`.
- **Pandora** may be open: it watches `info_v1.json` and reads it again before it uses or changes a setting.
  packdex waits half a second after the write, since Pandora notices the change with a delay. It adds its global
  JVM flags to those of the instance.

Rules:

- packdex MUST NOT read, copy or write a launcher's account files, and MUST NOT use its offline-name
  options (`--offline`, `--username`).
- **Pandora** does not support Quilt and reads an unknown loader as none, so a Quilt pack is refused.
- **Prism** allows one loader. Changing it removes the component of the old one, and `net.fabricmc.intermediary`,
  which Prism adds again.
- `launcher create` MUST NOT reuse or overwrite an existing instance folder.
- Arguments are passed as a list, never through a shell.
- **Prism** has no command to ask whether an instance is running. A Java process using its game folder
  proves it is running; otherwise the state is unknown. Prism holds instance settings in memory, so
  versions are changed only while Prism is closed.
- **Pandora** moves `mods/` to `original_mods/` in the instance folder while the game runs, and puts it back
  when the game ends. The folder is only a hint, since it stays when the launcher is killed. The instance is
  running when a `pandora_launcher --run-instance <name>` or a Java process in its game folder exists. If the
  folder exists and a Pandora launcher is open, or processes cannot be listed, it is also running. If the
  folder exists and nothing of Pandora is alive, the state is unknown (warn and continue), not running. Its file syncing can replace `options.txt` or link folders
  out of the instance, so `create` sets `disable_file_syncing`, and `link` warns when it is off.
- **Pandora** releases may lack `list`, `--world` and `--server`. Check `--help` before using them. If an
  option the user asked for is missing, stop and say so.

#### packdex's own launcher

With `--launcher packdex`, or without a link, packdex starts the game itself, as an offline player. So far
it can start **NeoForge** packs on **Linux on x86-64**; another loader, system or architecture is a usage
error that names `packdex launcher link`, and with prompts allowed `play` asks for an instance to link
instead. `packdex` has no `launchers.<name>` settings and cannot be linked. The flags `--player`,
`--accept-eula`, `--prepare` and `--detach` belong to it and are usage errors with another launcher.

The pack is installed into the client target of 4.3 (`run/client`, or the folder in `local.toml`), and the
game itself lives in the shared game folder of all packs: `$XDG_DATA_HOME/packdex/game` when that is
absolute, else `~/.local/share/packdex/game`, `~/Library/Application Support/packdex/game` on macOS and
`%LocalAppData%\packdex\game` on Windows. It is not the cache: emptying the cache must not end offline
play. The target holds the record `.packdex/game.json` of the running or last game, with how it ended when
packdex still ran then, and the output `.packdex/game.log` of the game. When that log passes 64 MB while
packdex runs, its middle is left out: the first 8 MB and the last 1 MB stay.

`play` does this in order, and stops at the first failure before anything is downloaded or changed:

1. Refuse a loader or system it cannot start, `--world` and `--server` together, a player without a name
   (`player_name` of 7.2, or `--player`), with `--frozen` a stale lock, and a game that already runs in
   the target (`conflict`).
2. Ask for Minecraft's EULA as `run server` does (4.5), with the link and "no" as the default. The answer
   is remembered in the shared game folder, never in the pack: a pack cannot accept it.
3. Install as in 4.3, and refuse the missing mods of 5.4 as the other launcher does. The target stays
   locked until the game has started, so that no install changes its mods in between.
4. Prepare the shared game folder: Mojang's data, the client, its libraries and sounds, and the loader's
   installer, as `run server` installs the loader. A version that is there needs no request, so a pack
   that was played or prepared once starts again without a network. `--prepare` stops after step 6.
   One pack prepares at a time; another one waits and says so. The installer runs in a folder of its
   own, and its files are moved in when it is done: preparing a version, also when it is cancelled,
   MUST NOT change what another prepared version or a running game uses.
5. Java as in 4.5, but only the exact version that Mojang's data asks for; a newer one is not used. When
   that version is not on this computer, packdex downloads Eclipse Adoptium's Temurin JRE of that
   major for this system into `java/` in the shared game folder, checks its published SHA-256 and
   unpacks it there, and reuses it without a network afterwards. The same major is kept once for all
   packs. The download needs a connection: without one the error is `network`, names the Java
   version and `java_paths` as the alternative. `java_missing` remains when neither the computer
   nor Adoptium has that major.
6. Java gets the effective client settings of 2.4; without a memory, the estimate of 2.5, at least
   `min_memory`. No player is needed for the steps so far.
7. Start, and wait until the game ends, unless `--detach` returns once it has started. The game gets the
   environment of packdex, which has the display to open its window on, without packdex's credentials.

The progress says for each stage what is being fetched, with the numbers of the downloads, and only when
something really is. A line says where the log is when the game starts.

`play` ends with 0 when the game ended cleanly. A game that ends badly by itself — an exit code other than
0, or a new crash report — is `game_failed`, exit 8, with its reasons, the crash report, the log and its
last lines, as `run server` reports a server that failed. The reasons name the suspected mods that the
report identifies, as `Suspected mod: <modid> (<jar>)`. Ending `play` with Ctrl+C stops the game with a
grace of 10 s and reports it as stopped, not as an error. While the game runs, `play` and `install` refuse
the target (`conflict`).

An offline player still needs to own Minecraft: there is no sign-in, so servers that check accounts,
Realms and skins do not work, and the name is that player there.

### 4.5 `run server`

`packdex run server` builds and starts a local test server in `run/server`:

1. Install the server side as in 4.3.
2. Choose Java. The major version comes from Mojang's version data (`javaVersion.majorVersion`: 17 for
   1.20.1, 21 for 1.21.1). Try `java_paths`, `JAVA_HOME`, `PATH`, then the system's usual folders, and
   check each one's real version. Prefer the exact version, accept a newer one with a warning, and
   otherwise fail naming the version needed. Do not assume the `java` on `PATH` is right.
3. Install the loader if this version is not there yet: download its installer, verify it against the published
   `.sha512` and run it. NeoForge has one for each version, on `maven.neoforged.net`. Those of Fabric
   (`maven.fabricmc.net`) and Quilt (`maven.quiltmc.org`) install any version, so packdex pins one of each.
4. Check the EULA. If `eula.txt` does not accept it, show the link and ask, with "no" as the default.
   `--accept-eula` answers it. `--yes` MUST NOT. The ask needs a terminal that `--json`, `--no-input`
   or `CI` does not hold back; without it or the flag, exit 7.
5. Start Java directly with NeoForge's argument files (`unix_args.txt` or `win_args.txt`), or with
   `-Djava.awt.headless=true -jar` and the launch jar of Fabric or Quilt, and `--nogui`. Without the property those two
   open a window when a mod fails, and wait.
   The console is passed through. Ctrl+C sends `stop`, then ends the process after 30 s.

Java also gets the effective server settings of 2.4, in both modes: `-Xms<min_memory>`, `-Xmx<memory>` and the
flags, in this order. They are separate arguments, before `@user_jvm_args.txt`, which packdex does not change;
Java uses the last value of a repeated option, so that file wins. If `memory` is not set, it is the estimate of 2.5,
from the lock as the install left it. The estimate is not used when `user_jvm_args.txt`, `JAVA_TOOL_OPTIONS`,
`JDK_JAVA_OPTIONS` or `_JAVA_OPTIONS` sets a heap size in any form: beside `-Xmx` a percentage has no effect, and Java
refuses a higher starting heap. Any other field that is not set adds nothing. Settings that do not fit together fail before
anything is downloaded or installed. Java refuses to start when the file selects another garbage collector than
the flags, or a maximum below `min_memory`; the error then names both places. The settings and their origins are
in the progress line and in `java_settings` of the result.

The server is ready when it logs `Done (<seconds>s)! For help, type "help"`, with the prefix of its loader. Nothing
else counts: NeoForge exits with code 0 even when a mod fails to load. A server that ends before it is ready, in either
mode, exits 8 with the reasons from the crash report, its path and the last log lines. Fabric writes no report when
mods do not fit; the reasons are then taken from the console. Reasons also name the suspected mods that the report
identifies, as `Suspected mod: <modid> (<jar>)`, from the loader's loading issues, `Suspected Mods` entries, stack
frames and Mixin errors.

`--check` is for CI. It uses its own folder, `run/check`, which it empties first except for
`libraries/` and what the loader's installer puts beside it, and a free port on 127.0.0.1. Once the server is ready it sends `stop` and exits 0. No result
within `--timeout` (default 5 minutes) also exits 8. It proves that the server side loads, not that the
client does. It MUST NOT empty a folder that packdex did not install into.

Mods are untrusted code: the Java processes MUST NOT receive packdex's credential variables. While the
server runs, packdex holds the folder's install lock, so another `install` cannot change it.

`accept_eula = true` in `config.toml` also accepts the EULA, for people who have decided once. A pack
cannot set it.

## 5. Resolution

### 5.1 Choosing a version

1. Take the project's files for the exact Minecraft version and loader. For Minecraft 1.20.1 only,
   files tagged `forge` are also accepted, after any tagged `neoforge`. A Quilt pack also accepts files tagged
   `fabric`, after any tagged `quilt`. Searches take the same tags.
   Resource packs and shaders are filtered by Minecraft version only.
2. Drop types less stable than `channel`.
3. If `pin` is set, keep only the match; it ignores `channel`. Zero or several matches is an error.
4. Take the newest by publish date; break ties by higher file ID.

If nothing is left, try the next source in `sources.prefer`, unless `source` is set. An
update stays on the entry's current source. If all fail, start again with each version of `accept_minecraft` in
step 1, in order. If that fails too, list what exists for nearby versions.

So a file for the pack's own version always goes before one for another version, even an older file or one from a less
preferred source, and `update` returns to it when it appears. The loader tags that fit are those for the pack's
version. The entry stores the other version, pairing uses it, and a new such file gives the warning
`other_minecraft`. The jar still has the last word: its own `minecraft` range is checked against the pack's version.

The loader metadata of every downloaded mod jar names the versions its required dependencies
accept. The `minecraft` ranges are checked against the pack's Minecraft version and the
ranges for the loader (`neoforge` and `forge`; `fabricloader`; `quilt_loader`) against its loader version, and the ranges are stored in the lock
so that they are re-checked whenever the pack versions change. A jar whose requirement does not
hold is an error (`loader_unsatisfied`) unless `--force` (on `add`, `install` and `update`); metadata or a range that cannot be read, or that
carries an unexpanded `${...}` placeholder, is skipped, with a warning when it cannot be read. `mods.toml` is read only when the jar
has no `neoforge.mods.toml`. A jar is read as the pack's loader reads it: see "Fabric and Quilt" below.
For NeoForge: A version without brackets is a recommendation that anything satisfies, as in
Maven. Like NeoForge itself, 1.21.1 also accepts ranges that hold for 1.21 (NeoForge 21.0.166), and
1.21.8 those that hold for 1.21.7 (21.7.26-beta). Ranges compare versions by
their numeric components, so a Forge-prefixed bound such as `1.20.1-47.1.110` is compared by its
Forge version. Entries accepted with `--force` are not re-flagged until the pack versions change.

**Fabric and Quilt.** Fabric reads `fabric.mod.json`; Quilt reads `quilt.mod.json`, else `fabric.mod.json`.

- Versions are ordered and ranges read as Fabric Loader does: semantic versions with any number of components, and
  `*`, `=`, `>=`, `<=`, `>`, `<`, `~`, `^` and `1.2.x`. Terms separated by spaces must all hold. Alternatives, a list in the
  jar, are joined with ` || ` in the lock. A version without an operator is that exact version, but in a
  `quilt.mod.json` it means `^`, and is stored so.
- `environment` limits a mod's requirements to that side.
- `breaks` is not checked, nor are Quilt dependencies that are `optional`, have `unless` or name several mods.
- Quilt stands in for a Fabric Loader version that only its own jar tells, so `fabricloader` ranges are not checked
  in a Quilt pack.

A file given to `add` is looked up by its content: on Modrinth by hash, then on CurseForge by fingerprint, size and
`sha1` if there is a key. A match becomes an entry of that platform, locked to the given file without a `pin`. If the file is less
stable than a release, the entry gets its `channel`. The file stays a `local` entry, with a warning, if the platform does not
list it for the pack's versions, its author does not allow downloads by other tools, or the lookup failed. `--source local`
skips the lookup, and a file that already is a local entry stays one.

`update --minecraft` and `update --loader-version` change these fields in `packdex.toml` and resolve every entry for
them. Without `--loader-version`, a new Minecraft version gets the NeoForge version that `init` would pick. The new version
is taken out of `accept_minecraft`. Rules:

- Nothing is written unless every entry fits. An entry is in the way as `missing` (no file), `pinned` (its pin has
  none) or `dependency` (it needs one that has none). All of them are found in one run.
- `--drop-missing` removes `missing` entries from the manifest, and only those. A failure other than `no_version` or
  `not_found` never counts as missing.
- `--check` writes nothing. It exits 7 when the change would work and 4 when something is in the way.
- A jar that rules out the new versions is `loader_unsatisfied` as above. Every such entry is named.

### 5.2 Dependencies

Only `required` ones are added, repeatedly, until nothing is missing. Match each against the lock by
platform ID, then counterpart ID, then mod ID, before adding it. Cycles are allowed. A dependency
naming an exact version pins it for that resolution; conflicting exact versions are an error that
names both parents. A dependency that is not in the manifest and has no `release` file uses the newest
`beta`, else `alpha`, with a warning, since it has no `channel` to set. An entry another one declares
`incompatible` is an error unless `--force`.

After `rm`, entries without a `request` that nothing needs are removed.

The other platform's ID is looked up only when no entry has the dependency under its own platform's ID, or
when the parent has `ignore_dependencies`.

In a Quilt pack an entry for QSL meets a dependency on any version of Fabric API, and one for Quilt Kotlin Libraries
that on Fabric Language Kotlin, since they contain the other and cannot be loaded beside it. packdex never swaps one for the
other.

### 5.3 Pairing by size

Used when hashes are unavailable. Candidates are the counterpart project's files for the same
Minecraft version and loader.

1. Keep candidates with exactly the same size. None: `none`.
2. One left: accept, unless its normalised version clearly differs and its publish date is more than
   7 days away. Then `pending`.
3. Several left: keep those with the same filename, else the same normalised version, where
   normalising drops the Minecraft version, loader name and separators.
4. Exactly one left: `size`. Otherwise `pending`. Never guess.

Step 3 matters in practice: MezzConfig 0.7.3 and 0.7.4 for NeoForge 1.21.1 are both 347,845 bytes
on CurseForge.

If the candidate list is incomplete, for example after an error on page two, the result is `pending`,
not `none`.

### 5.4 What mods need of each other

The loader goes by what the jars declare, not the platforms, so the locked `requirements` on other mods are
compared with the `mods` and `nested_mods` of the pack, for the client and the server apart:

- Only mods that start on and are installed on that side count, both as needing and as having a mod.
- NeoForge starts the newest copy of a mod, whichever jar has it, so that one counts. Fabric and Quilt look for copies
  that fit together, so any copy that fits will do. Versions are ordered as in 5.1, for NeoForge as Maven does.
- Only required dependencies are checked. A mod in the entry's `ignore_dependencies`, by mod ID or by the key
  of an entry that has it, is not. An unknown version or unreadable range is accepted.
- Nothing is reported for a side while one of its jars was not read in full, or while `files/*/mods` has jars,
  since those may have the mod. Nothing is reported at all while `packdex.toml` has mods that are not locked.

A mod that nothing has is `mod_missing`; one outside the range is `mod_version`. Both are warnings, never errors.
Commands that resolve report only those that the old lock did not have; installing a pack as locked reports
those of the installed side; `audit` reports all, and fails on them with `--strict`. `play` refuses to start
with them (section 4.4).

packdex does not guess which project has a missing mod. `add --missing` takes no references and asks for
proof: for each missing mod ID it searches (up to 6 hits), resolves each hit for the pack as a dry run, reads
the jar, and keeps the project only when the mod is no longer missing and no requirement on it is unmet.

- One such project, or the one the user picks when several are left, is added with `channel` and `--force` as
  given, and the check runs again, since the project can need more. At most 10 projects are added in one run.
- Several without a way to ask (`--yes`, `--json`, `--no-input`, `CI`, no terminal), none, or `--dry-run`: nothing is added. The
  result lists each mod that is still missing, the entries that need it and the projects that were verified.
- Refs, `--pin`, `--tag`, `--asset`, `--source`, `--type`, `--side` and `--optional` are usage errors with it.

Jars left unread by an import or an older packdex are read once they are in the download cache. Nothing is
downloaded for it.

## 6. Import and export

Exports MUST be reproducible: fixed zip timestamps (1980-01-01), sorted entries, no local paths. A file of `files/` that
is executable is stored as executable; everything else is not.
Default name: `dist/<slug of name>-<version>-<target>.<ext>`.

### 6.1 Modrinth `.mrpack`

`modrinth.index.json`, `formatVersion` 1:

| Index field | From |
|---|---|
| `name`, `versionId`, `summary` | manifest |
| `dependencies` | `minecraft`, and `neoforge`, `fabric-loader` or `quilt-loader` = `loader.version` |
| `files[].path` | folder + filename |
| `files[].hashes` | `sha1` and `sha512`; computed from the download if missing |
| `files[].downloads` | Modrinth, GitHub or GitLab URL, RFC 3986 encoded |
| `files[].env` | effective side: `required` or `unsupported`; `optional` when `optional = true` |

`files/common`, `client`, `server` become `overrides`, `client-overrides`, `server-overrides`.
Bundled entries go in the matching overrides folder.

**Default options.** Launchers may replace a player's `options.txt` when they update a pack. So a `.mrpack` and a
CurseForge zip store the client's `options.txt` of `files/` where a mod in the pack takes it from. The mod is recognised by its
ID, or its project on Modrinth, and MUST be on for the client and not optional:

| Mod ID | Stored as |
|---|---|
| `defaultoptions` | `config/defaultoptions/options.txt`, and its `key_` lines as `keybindings.txt` next to it |
| `yosbr` | `config/yosbr/options.txt` |

The first match wins. Without such a mod, or when `files/` already has one of those files, `options.txt` stays where it is, with the
warning `options_replaced`. `--strict` stops on it and on `options_no_version`.

### 6.2 CurseForge zip

`manifest.json`, `manifestType` `minecraftModpack`, `manifestVersion` 1:

| Manifest field | From |
|---|---|
| `minecraft.version`, `modLoaders[0]` | `minecraft`; `<loader.name>-<loader.version>`, `primary: true` |
| `minecraft.recommendedRam` | `java.client.memory` of the manifest, else the estimate of 2.5 without the limit of this computer; in MiB. CurseForge does not document the field, and whether its app uses it is unverified |
| `files[]` | `projectID`, `fileID`; `required` is false only for optional entries that start off |
| `overrides` | `"overrides"`: `common` + `client` + bundled |

Server-only entries are left out. The loader ID for Minecraft 1.20.1 MUST be checked against a pack
made by the CurseForge app before release; it is unverified. `modlist.html` is included.

### 6.3 Bundling

An entry with no record the target accepts must be bundled. First matching row wins:

| Condition | Result |
|---|---|
| `redistribute = false` | Stop |
| `redistribute = true` | Bundle |
| CurseForge `distribution` is `false` | Stop |
| `source` is `local` | Bundle, warn |
| License forbids it (`LicenseRef-All-Rights-Reserved`) | Stop |
| License is on the allowed list (OSI-approved SPDX IDs, CC0, CC-BY, CC-BY-SA) | Bundle |
| Anything else, including no license | Bundle, warn |

"Stop" lists every blocked entry at once and writes nothing. `--strict` turns warnings into stops.
`bundled.md` lists each bundled file, license and project link.

The license lookup uses Modrinth, then ModDex. Modrinth's answer is stored in the lock when the entry is
resolved. For a file to be bundled from a platform that still has no license, `export` asks the catalog,
which is ModDex, falling back to the platforms. This never fails the export and does not change the lock:
without an answer there is no license. ModDex gives a license's display name, not an SPDX ID, so the name
allows or forbids bundling only when it is such an ID or "All Rights Reserved"; otherwise the file is
bundled with a warning.

### 6.4 Server pack

A zip of `mods/` for the server side, `files/common` + `files/server`, and `bundled.md`. It does not
contain the loader. Every jar in it is redistributed, so 6.3 applies to all of them.

### 6.5 Import

| From | Mapping |
|---|---|
| packdex archive | Taken over as it is, see 6.7 |
| `.mrpack` | Look up files by `sha1` on Modrinth. Unknown GitHub URLs become `github`, others `url`. Overrides map to `files/`; jars in overrides are looked up by hash, else become `local` |
| CurseForge zip | `files[]` become `curseforge` entries pinned in the lock; overrides as above. `recommendedRam` becomes `java.client.memory`, with `format = 3`; `0` is none, and a value that is no size is dropped with a warning |
| packwiz | `pack.toml` versions; each `.pw.toml` by its `[update]` table; `side`, `pin` and `option` map directly; `acceptable-game-versions` becomes `accept_minecraft`, in reverse, since packwiz puts the preferred one last; other indexed files go to `files/common/`. Without a CurseForge key, see below |

Import keeps exact versions in the lock without writing `pin`, except for packwiz `pin = true`.
Entries needed only by others still get a `request`, since imported packs do not say which mods were
chosen on purpose. Another loader, several loaders, or a Minecraft version below 1.20.1, is an error. Archives are
limited to 100,000 files, 4 GB unpacked and a 200:1 ratio per file. The ratio is not
checked for files up to 1 MiB.

**CurseForge files without a key.** A CurseForge zip is refused: it names files only by ID. packwiz stores a hash, so
each CurseForge file is looked up on Modrinth by its `sha1` or `sha512`:

- A match is the same file. The entry comes from Modrinth, with the CurseForge IDs as its other record and the
  pairing `sha1`.
- Without a match, the entry goes only into `packdex.toml`, with `source`, `curseforge` and, as the lock cannot hold
  the version, `pin`. The lock is therefore stale. The warning `key_missing` names these entries, and `install`
  locks them once there is a key.
- A file outside the entry folders that has no match is an error, since there is nothing to write down for it.

`rm` leaves CurseForge entries that are not locked as they are while there is no key, with the same warning. Other
commands that resolve fail with `key_missing`.

### 6.6 Web pages

`packdex site [pack folder...]` writes `index.html`, `cabin.woff2` and `cabin-OFL.txt` (the font and its license) to `website/`
in the pack, or to `--output`. It needs a current lock and does not change the pack.

For several packs, `index.html` is a front page, and each pack gets the same files in a folder named with the
slug of its name. A later pack with a slug that is taken adds its version; if that is taken too, it is an error.
`--output` is then required, and asked for in a terminal when prompts are allowed. A run replaces the site that packdex wrote there before, including
pages of packs that are not named any more. Pages that do not belong to a front page stay.

The front page lists each project once. Projects of two packs are the same if they share a project ID on Modrinth
or CurseForge, or a file, or else a mod ID, but a mod ID MUST NOT join projects that a platform keeps apart. Two
copies have the same version if they share a file or have the same version on one platform. Copies from different
sources are compared by the version in their jars. If either is unknown, the page MUST say that the version may
differ.

| On the page | From |
|---|---|
| Name, version, summary, Minecraft, loader | manifest |
| Settings: `authors`, `license`, `java`, `accept_minecraft` and `server_mods_on_client` | manifest, only those that are set. `local.toml` MUST NOT be used |
| Project name | The platform, else the lock. For `url` and `local` mods the name that the jar gives itself, else its mod ID |
| Description, icon | Modrinth, else the catalog |
| Categories, and the order of well-known mods | Modrinth |
| Side | Effective side; where that is `both`, the detected side |
| What a mod needs | `dependencies`, and `requirements` that exactly one other entry meets |
| Config files | Paths, sides and settings of the files in `files/` |

- **Config files** are those in `config/`, `defaultconfigs/` and `serverconfig/`, `options.txt`, and settings files at
  the top of the game folder. A file is listed under the one mod whose ID, else whose key, is the name of a folder or file in
  its path, ignoring case, punctuation and endings such as `-client`. If no mod or several fit, the page MUST say that the
  file is not matched. A path is listed once for each side if the sides get different files.
- The page shows the lines of config files in known text formats, without empty lines and lines that only hold a
  comment. Comments stay in YAML, in `options.txt` and in files with values over several lines. Files over 256 KiB, or
  over 32 KiB without comments, are only named, and so are the files of quest mods. packdex does not look for
  credentials in them: a pack gives these files to every player anyway.
- All other files in `files/` are listed by path only.
- A comparison of two packs has a row for each pack setting that a pack on the site has.
- The page MUST NOT show the names of downloaded jars, hashes, download counts or the contents of files that are not config files. Files in `mods/`,
  `resourcepacks/` and `shaderpacks/` below `files/` are only counted. Hidden files and
  `config/embersquesting/`, whose names give away hidden quests, are left out.
- Modrinth MUST be asked without the user's token, and the keyring is not opened.
- If Modrinth cannot be reached, nothing is written. Projects that no platform describes give the warning
  `details_missing`.
- An `index.html` without packdex's `generator` mark MUST NOT be replaced, and then nothing is written. A page
  folder that is a link is refused. Other files stay.
- The same pack and the same answers give the same bytes. The page itself makes no API requests; it loads icons
  from the platforms' image hosts.

### 6.7 packdex archive

`export packdex` writes a pack as `dist/<slug of name>-<version>-packdex.zip`, which `import` and `install` read:

| In the zip | From |
|---|---|
| `packdex.toml`, `packdex.lock` | The files' own bytes |
| `files/common/`, `files/client/`, `files/server/` | As they are (4.1), for both sides |
| `jars/` | The files of `local` entries |

- Every other entry is only referenced, by the lock. So 6.3 applies to `local` entries alone, and the side, pairing and
  `options.txt` rules of the other targets do not apply.
- `export` and `import` list the CurseForge entries without an exact pairing as `needs_key`: they cannot be installed
  without a key. Those whose `distribution` is `false` are `manual` instead. This is no warning.
- `import` writes the same bytes, asks no platform and downloads nothing. The lock MUST be current and valid, and each jar
  MUST have the locked `sha512`.
- A zip of a pack folder is an archive too, also inside one or more wrapping folders. The `packdex.toml` nearest to the
  root counts; several at that depth are an error. Other files are ignored, but a `.packdex/` folder is an error.
- `install` takes any readable zip for an archive, and another pack format in it is an error. Other files go to Git.
  An entry to be downloaded by hand cannot be installed from an archive, since that needs a `jars/` folder that stays.
- There is no version of the archive itself: `format` and `lock_version` say what is in it.
- The limits of 6.5 apply. An export stores a file unpacked that would shrink more than they allow.

## 7. Local and user settings

### 7.1 `local.toml`

`local.toml` holds `format = 1`, `client` and `server`: absolute game folder paths, and
`[launcher]`: the linked launcher instance. `[java.client]` and `[java.server]` override the pack's Java
settings on this computer (2.4). `install --to` inside a pack folder writes the path of its
side.

`local.toml` MUST NOT hold commands or program paths, and MUST be refused if Git tracks it. Otherwise a
cloned pack could choose a program to run or a folder to write to. For the same reason its JVM flags follow
the rules of 2.4. **[code]**

- A file is tracked if the index of the repository around the pack folder holds it, changed or not, under
  any spelling the file system treats as the same file. The error names the file and `git rm --cached`.
- It is also refused if `.packdex` or `local.toml` is a symlink, or `.packdex` is itself a Git repository.
- If there is a repository but Git is not installed or fails, the file is refused, since it cannot be shown
  to be untracked. Without a `.git` in the pack folder or above it, or without the file, Git is not run.
- The repository's configuration MUST NOT be able to run a program during this check.

`launcher link` and `launcher create` write `[launcher]`: `name`, `instance`, and `managed`, which is
true when packdex created it. `estimated` is true when the memory of its record is an estimate (4.4). `play` and `create` also write `[launcher.java]`, the record of 4.4: the same
fields as `[java.client]`, but `min_memory` may be more than `memory`. The [local schema](schemas/local.schema.json) includes the table. Commands that
write `local.toml` keep the tables and fields they do not change.

### 7.2 `config.toml` and the cache

| System | `config.toml` | Default cache |
|---|---|---|
| Linux and other Unix | `$XDG_CONFIG_HOME/packdex/config.toml`, else `~/.config/packdex/config.toml` | `$XDG_CACHE_HOME/packdex`, else `~/.cache/packdex` |
| macOS | `~/Library/Application Support/packdex/config.toml` | `~/Library/Caches/packdex` |
| Windows | `%AppData%\packdex\config.toml` | `%LocalAppData%\packdex` |

A relative `XDG_CONFIG_HOME` or `XDG_CACHE_HOME` is an error. No option or environment variable names
another config file. It MUST NOT be read from the pack, game or current folder. A missing file means the
defaults. `packdex config path` prints where it is.

| Field | Default | Meaning |
|---|---|---|
| `format` | | `1`, required |
| `catalog` | `auto` | `auto`, `moddex` or `direct`. `--catalog` overrides it for one run |
| `cache_dir` | see above | Shared download cache, an absolute path |
| `concurrency` | `8` | Parallel downloads, 1 to 32 |
| `java_paths` | empty | Extra Java programs to consider for `run server`, tried first |
| `player_name` | empty | The name of the offline player that packdex's own launcher starts the game as (4.4): 3 to 16 characters of A-Z, a-z, 0-9 and `_` |
| `launchers.<name>.command` | found on `PATH` | List: program and leading arguments, such as `["flatpak", "run", "org.prismlauncher.PrismLauncher"]` |
| `launchers.<name>.dir` | see 4.4 | The launcher's data folder |

Unknown fields are errors. The [config schema](schemas/config.schema.json) lists the
fields that are implemented.

`config set <key> [value]` changes one setting and `""` removes it. It keeps comments and order unless
the file is written in a form it cannot edit by line. `config.toml` MUST be created with mode 0600 where
supported.

### 7.3 Credentials

| Setting | Environment variable |
|---|---|
| `credentials.curseforge_api_key` | `CURSEFORGE_API_KEY` |
| `credentials.modrinth_token` | `MODRINTH_TOKEN` |
| `credentials.moddex_token` | `MODDEX_TOKEN` |
| `credentials.github_token` | `GITHUB_TOKEN` |

A credential comes from its environment variable, else from the system keyring: the macOS Keychain, the
Windows Credential Manager or a Linux Secret Service, under the service `packdex` and the setting's name
without `credentials.`. An empty variable is ignored. `config set` saves one in the keyring and `""` deletes
it. Leave out the value to type it at a hidden prompt or pipe it in, which keeps it out of the shell
history. On a terminal the value is asked at the prompt only when prompts are allowed; otherwise the
command exits 2 without reading and names the variable and the pipe. `config get` and `config list` show a
credential only as `set`, and where it comes from.

- packdex MUST NOT write a credential to a file. Without a keyring `config set` fails (`keyring`) and names
  the environment variable.
- Reading: no keyring is not an error and gives no warning. One that fails or does not answer in 30 seconds
  gives the warning `keyring_failed` and is not asked again in that run.
- Commands that need no credential do not open the keyring.
- The Modrinth token is a personal access token, sent as it is in `Authorization` to the API and never to the
  download host. It is only needed for projects that are not public.
- A `[credentials]` table in `config.toml`, which older versions wrote, is accepted but not used. Each run
  warns (`credential_in_config`) until `config set` has saved or deleted each credential, which also removes
  it from the file.

Credentials MUST NOT appear in the manifest, lock, state, logs or errors, and MUST NOT be sent to any
host but their own, including after a redirect.

### 7.4 Requests to Modrinth

Modrinth allows 300 API requests a minute for each address, with or without a token. packdex:

- asks for projects, locked versions and hashes in bulk, and for nothing twice in one run;
- finds the newest files in bulk by the hash of the locked file, or of any file of the project for a new
  entry, for the pack's Minecraft version, the entry's channel and one loader at a time, in order of
  preference (5.1). A project's list of versions is only asked for when that gives no answer, and for pins.
  The choice MUST be the same either way;
- sends at most 280 API requests a minute and then waits. Downloads do not count;
- waits as long as Modrinth says, up to a minute, when it is refused for asking too often;
- reuses a project's list of versions for up to 5 minutes, only while the project's `updated` time is the same.

ModDex allows fewer requests. When it refuses one for asking too often, packdex does not ask it again until the
time it gave has passed, uses the platforms directly and warns (`catalog_unavailable`).

### 7.5 Requests to CurseForge

CurseForge does not say how many requests it allows. It blocks a key that sends too many, with status 429 or with
status 403 and a page that says "Request blocked". packdex:

- asks for projects, files and fingerprints in bulk, and for nothing twice in one run. A list of files is still one
  request or more for each project and loader;
- keeps download URLs in memory only, and asks for a file again when its URL fails;
- does not ask for the files for other Minecraft versions to explain that there is none for the wanted one;
- sends at most 120 API requests a minute and then waits. Downloads do not count;
- sends no more API requests in a run after a block. The error is `rate_limited`, not `unauthorized`, so that an
  install can use the paired Modrinth files. Any other 403 means that the key was rejected.

## 8. Command output

`--dir <path>` (`-C`) runs a command as if it was started in that folder: the pack is searched from there
upwards, and every other relative path starts there. A relative `--dir` starts from the current folder. The
path of a `packdex.toml` stands for its folder. An empty value, a path that does not exist and any other file
are usage errors.

With `--json`, stdout is exactly one object:

```json
{
  "schema": 1,
  "ok": false,
  "degraded": true,
  "data": {},
  "warnings": [{ "code": "catalog_unavailable", "message": "ModDex is unavailable" }],
  "error": { "code": "lock_stale", "message": "...", "hint": "Run packdex install", "entries": ["jei"] }
}
```

`error` appears only when `ok` is false. When several references of `add` are wrong, or several entries have
no file, nothing is written, `code` is that of the first and `entries` has one `name: reason` for each.
Codes are stable; messages are not. Progress and logs go to stderr.

| Exit | Meaning |
|---|---|
| 0 | Success, including with warnings |
| 1 | Other failure |
| 2 | Wrong usage, unknown command, several packs to choose from (8.2), or invalid `config.toml` |
| 3 | Invalid or stale manifest or lock, or a file written for a newer packdex |
| 4 | Could not resolve: no version, conflict, ambiguous, a jar's loader requirement unmet |
| 5 | Network or platform failure |
| 6 | Integrity: hash or size mismatch, unsafe path |
| 7 | Blocked by policy: bundling, `--strict`, `update --check` found updates, EULA not accepted |
| 8 | `run server`: the server crashed or was not ready in time. `play` with packdex's own launcher: the game ended badly |

### 8.1 Prompts

A prompt only fills in what a flag, argument, environment variable or stdin can also supply. Prompts go to
stderr, so stdout keeps the result alone. They are shown only when stdin and stderr are both terminals and
nothing holds them back: `--json`, `--no-input`, a non-empty `PACKDEX_NO_INPUT`, or a non-empty `CI` that is
not `0` or `false`. `--yes` skips the other prompts, but never the one for the EULA. With prompts off, a
command fails fast and names what is missing; piped input is still read where a command reads a value from
stdin. A cancelled prompt, for example with Ctrl+C, ends the command with `cancelled` and exit 1.

When prompts are allowed, a command also accepts a missing argument that a picker fills in: `export` asks for
the target, `rm` asks for the entries and a confirmation, `launcher link` and `create` ask for the launcher and
the instance (`create` asks for a new name), and `add` without references asks what to look for and which of
the hits to add, as `mr:` or `cf:` references. `repo` asks for the CI pin and the Pages workflow (§10). `add --missing` keeps the projects that earlier rounds of the
same run added when the rest is cancelled.

`pin` and `why` ask for an entry, `config get` and `set` for the
setting (and `set` for its value; an empty answer keeps the current one), `search` and `import` for their
argument, and `info` searches and asks for the project. `play` asks which instance to link, or creates one,
when packdex's own launcher cannot start the pack (4.4); otherwise it asks for the player's name, which is
saved with `config set`, and for the EULA (4.4). `capture` without a path asks which of the listed files to copy; none only lists them. `init`
preselects the newest Minecraft version that the loader has a release for, or that `--loader-version` is for.

### 8.2 Finding the pack

A command that works on a pack uses the first of these:

1. The pack named with `--pack`, from the workspace around the start folder (`--dir` applies first). The name is
   that of the pack's folder; `packs/` before it is allowed.
2. The nearest folder with a `packdex.toml`, from the start folder upwards.
3. A pack of the workspace around the start folder. One pack is used, and `Using packs/<name>` goes to stderr, also
   with `--json`. With several, a prompt asks (8.1); without prompts the error is `pack_ambiguous`, with the names
   in `entries`.

The **workspace** is the nearest folder with at least one `packs/<name>/packdex.toml`, from the start folder up to
the folder that holds `.git`. Outside a Git repository only the start folder itself counts. Nothing deeper than
that is searched, there is no file that lists packs, and symlinks at `packs`, `packs/<name>` or its `packdex.toml`
are not followed.

- `--pack` and the workspace choose only the pack. Relative paths still start from the start folder.
- `search`, `info` and `launcher list` also work without a pack. They use the only pack of a workspace, but with
  several they go on without one and do not ask. A `--pack` that does not exist is still an error (`pack_not_found`).
- `install` without a source looks at the origin recorded in the target before 3.
- `--pack` is a usage error with a source for `install` or with pack folders for `site`. `init`, `import`, `repo` and
  `config` do not have it. `repo` refuses a folder by 2 alone.

## 9. Versioning

Manifest `format`, `lock_version` and `state_version` change separately.

- Adding an optional field also needs a new number, because unknown fields are errors.
- A newer number than the tool knows: stop and say to upgrade. Never rewrite the file.
- An older lock or state: migrate in memory, write on the next change.
- `lock_version` 2 replaced `mod_ids` with `mods`, added `nested_mods`, and gave `requirements` sides and other
  mods. Entries of a version 1 lock count as not read in full.
- `lock_version` 3 added `minecraft` to entries. A version 2 lock needs no other change.
- `state_version` 2 added the origin `archive`. Version 1 needs no other change.
- Manifest `format` 2 added `accept_minecraft`. Format 1 stays valid and is not rewritten.
- Manifest `format` 3 added `java`. Formats 1 and 2 stay valid; `packdex java set` raises the number.
- `local.toml` stays at `format = 1`: it is not shared, so only the packdex on that computer has to know its
  tables. An older packdex refuses a file with a table it does not know.
- An older manifest: read it; `packdex migrate` rewrites it (**planned**, needed once there is a format that cannot be used as it is).

## 10. Workspace template

`packdex repo [dir]` writes a **workspace**: a Git repository that holds several independent packs under
`packs/`, each a normal pack folder with its own `packdex.toml` and `packdex.lock`. The template is built
into packdex. The workspace holds no pack, no sample mod list and no default Minecraft version; a pack is
created with `packdex init packs/<name>`. Commands find the packs from anywhere in the repository (8.2).

| Written | In Git | Purpose |
|---|---|---|
| `README.md`, `docs/` | Yes | How the workspace works |
| `AGENTS.md` | Yes | Instructions for coding agents |
| `.agents/skills/packdex/`, `.claude/skills/packdex/` | Yes | The packdex skill for coding agents, unless `--no-skills` |
| `packs/.gitkeep` | Yes | The pack folder |
| `scripts/` (Bash, mode 0755) | Yes | Pack discovery, validation, site build, client install |
| `.githooks/` (Bash, mode 0755), `scripts/rebuild-site.sh` | Yes | Rebuild `website/` when packs change, unless `--no-hooks` |
| `.gitignore`, `.gitattributes` | Yes | Keep generated output and secrets out; `.sh` and hook line endings |
| `.github/actions/setup-packdex/`, `.github/workflows/` | Yes | CI, unless `--no-ci`; the Pages workflow only with `--pages` |

- The command is refused (exit 2) when the target folder is a pack or below one, and when `--pages` is
  combined with `--no-ci`, or `--update-skills` with `--no-skills`.
- **Never overwrites.** A file that exists is kept and reported as skipped. Only `.gitignore` and
  `.gitattributes` gain the missing template lines, as `init` does for `.gitignore`, and the setup action
  gets another ref when there is a new pin; the rest of that file stays as it is. Running
  the command again reports everything as kept and changes nothing else. A symlink on any written path is
  refused (exit 6) instead of being followed.
- **The agent skill** is the one of the running packdex (`skills/packdex/`), written as two copies, not links.
  A skill folder that exists is kept as a whole, and nothing is added to it. `--update-skills` replaces its
  changed files and adds the missing ones; other files in it stay. A skill folder behind a symlink is left out
  with the warning `repo_skill_linked`, because a workspace may link one agent's skills to another's.
- `git init` runs unless the folder or one above it already has `.git`, or `--no-git` was given. Without
  Git installed the files are still written, with a warning.
- **Git hooks.** `post-commit`, `post-merge` and `post-rewrite` (rebases only) run the site script when
  `packs/` differs between the commit before and after. During a rebase only `post-rewrite` builds. They never
  fail the Git operation: a failed build only says so. Switching branches does not rebuild.
  - Git runs them only with `core.hooksPath` naming the folder, relative to the top of the repository. The
    command sets it only in a repository that it initialized in that run.
  - In any other repository it changes no Git setting, and the text output gives the `git config` command.
  - A `core.hooksPath` with another value, also a global one, stays. So does an unset one when `.githooks/`
    holds anything but unchanged template hooks. Both give the warning `repo_hooks_off`.
- **The CI pin.** The workflows build packdex from source at a ref: `go install
  github.com/rigerc/packdex/cmd/packdex@<ref>`. The ref comes from `--pin`, else from the workspace
  when it already has one, else from the version of the running packdex: a tag gains its `v`, a git describe ref loses its distance count, a pseudo-version and a
  commit are used as they are. A dev or dirty build gives none; the command then warns, and the setup
  action fails in CI with a message instead of installing an unpinned packdex. A pin may hold only
  letters, digits, `.`, `_`, `-` and `+`, because it becomes part of a shell command.
- **Prompts** (§8.1). When allowed, the command asks for the pin when none was found, and whether to add the
  Pages workflow when it is not there. Without prompts, and with empty answers, there is no pin and no Pages
  workflow. Nothing is asked with `--no-ci`, or for a folder that is refused.
- `--dry-run` plans and reports what would be created, updated and skipped, and writes nothing.
- `--json` reports `dir`, `created`, `updated`, `skipped`, `pin`, `git_initialized`, `hooks_path`, `hooks_enabled` and
  `dry_run`.
- The generated workflows validate every pack with `packdex install --frozen` and `packdex export
  modrinth --check`, so a stale lock fails CI instead of being refreshed. The Pages workflow
  (`--pages`) publishes only for public repositories.
