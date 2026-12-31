# packdex archives: plan

Status: agreed on 2026-12-31. All steps are built, with the assumptions of section 10. Researched against `a828d12`.
[SPEC.md](SPEC.md) wins where it differs.

`packdex export packdex` writes a pack as one zip that packdex itself can read, with `import` and `install`. It is for
handing a pack to someone without a Git repository: a co-author, a tester or a server host. A pack may mix CurseForge and
Modrinth mods, and stays that way: no other export keeps both records of a mod.

```
packdex export packdex                        # dist/my-pack-1.0.0-packdex.zip
packdex import my-pack-1.0.0-packdex.zip      # a pack folder to work on
packdex install my-pack-1.0.0-packdex.zip     # a game folder; `packdex install` updates it later
```

## 1. What happens today

| Case | Result |
|---|---|
| `export modrinth`, then `import` | Loses pins, `redistribute`, comments and what was only a dependency |
| `import` of a zipped pack folder | `this is not an .mrpack, CurseForge zip or packwiz pack`, exit 3 |
| `install` of a zipped pack folder | Treated as a Git remote: `does not appear to be a git repository`, exit 5 |
| CurseForge mod with a proven identical file on Modrinth, `install` without a CurseForge key | Fails with `key_missing`. The Modrinth file is used only when CurseForge is down |
| Executable file in `files/server/` | A folder install keeps 0755; `export server` stores it as 0644 |

The last row is a bug in the present server export. `addEntry` in `zipw.go` sets 0644 for everything. The new format
needs the same fix, so it comes first.

## 2. The archive

| In the zip | From |
|---|---|
| `packdex.toml` | The file's own bytes, so comments and order survive |
| `packdex.lock` | The file's own bytes |
| `files/common`, `files/client`, `files/server` | As they are, for both sides |
| `jars/<path>` | Only files that a `local` entry of the lock names |

D1. **It holds references, not mods.** Whoever installs it downloads from the same places as the lock says, checked by
`sha512`. The archive stays small, and only `local` jars are redistributed. The price: installing needs a network, and some
CurseForge entries need the recipient's own key (section 5).

D2. **No manifest of its own.** A `packdex.toml` at the root identifies the archive, and `format` and `lock_version`
already version the content. An archive for a newer packdex fails with the existing `format_too_new`.

D3. **The extension stays `.zip`.** The usual name pattern already gives `<slug>-<version>-packdex.zip`, and any tool can
open it.

D4. **Only the four rows above are written, and only they are read.** `.packdex/`, `.git/`, `run/`, `dist/`, `website/`,
unused jars and loose files such as a README stay out. On reading, other files are ignored, except that an archive with a
`.packdex/` folder is refused, as SPEC 1.2 already requires: its `local.toml` could choose a folder to write to (SPEC 7.1).

D5. **A zip of a pack folder works too**, if `.packdex/` is left out, also when it is wrapped in one folder, as GitHub's
"Download ZIP" is. `.packdex/` is refused inside that folder as well, where the present check does not look. If several
folders at the same depth hold a `packdex.toml`, as in a workspace, it is an error that lists them.

## 3. Export rules

- The lock must be current, as for every export.
- SPEC 6.3 applies to `local` entries: bundled with a warning, or stopped by `redistribute = false`. So `--strict` stops
  on a local jar unless it has `redistribute = true`. Every other entry is a reference.
- There is no side filter, and `options.txt` stays where it is (no 6.1 rerouting, no `options_replaced`).
- `unproven_pairing` and `optional_bundled` do not apply: the locked file is the one that gets installed, and optional
  entries stay optional.
- Two entries may share a path if no side has both (SPEC 3.5). `makePlan` refuses that for any two entries it exports,
  so this target must check per side.
- `dist/bundled.md` is written next to the zip as usual, not into it.
- Same pack, same bytes. One exception: Windows has no executable bit, so a pack with scripts gives other bytes there.

## 4. Reading it

### 4.1 `import`

`packdex import <file> [--to <folder>]` makes a pack folder, as for the other formats: a new or empty folder, named after
the pack by default, and nothing left behind on a failure. What differs:

- **Nothing is translated.** `packdex.toml` and `packdex.lock` get their original bytes. `Imported.Write` renders both again
  today, which would drop comments.
- **No platform is asked**, so it works offline and without a CurseForge key, also for a pack full of CurseForge mods. The
  other formats look files up by hash.
- **Every entry keeps its source, both platform records and its pairing.** The new pack can be updated, paired and exported
  to Modrinth and CurseForge like the original. `not_locked` is always empty.
- Entries that are `pending` stay so; `packdex pair` finishes them.
- A pack *folder* is refused with the hint that it is a pack already.

### 4.2 `install`

**`install <file>`** unpacks to a temporary folder, installs exactly as locked like a folder source, and removes the
folder. Everything is staged in the game folder before anything is applied, so finishing an interrupted install does not
need the archive.

- A named file that is a readable zip is an archive. Everything else goes to Git as before.
- An `.mrpack`, CurseForge zip or packwiz zip is refused, with the hint to `import` it.
- `--ref` is a usage error, as for folders.
- The state records `{"type": "archive", "path": "<absolute path>"}`. `packdex install` without an argument reads that
  path again. If the file is gone, the error names it and says to give the new file.

**State version 2.** `state.json` needs a new origin type. An older packdex would call such a file invalid and suggest
removing it, which loses track of every installed file. With a new number it says to upgrade instead. Version 1 is
read as it is and written as 2 on the next change (SPEC 9). Reusing the type `folder` for a file would avoid this, but
older versions would then fail on it with a wrong message.

Both commands use the checks of SPEC 6.5: paths, links, 100,000 files, 4 GB and 200:1. The lock must be current and valid.

## 5. Packs with CurseForge and Modrinth mods

Each entry has one installed `source` and up to two platform records. The archive carries all of it, so export and
import need nothing more. Installing is where the two platforms differ, since CurseForge needs a key:

| Entry | Recipient without a key |
|---|---|
| Source Modrinth, GitHub, `url` or `local` | Works |
| Source CurseForge, pairing `sha1` or `fingerprint` | **New:** the Modrinth file is downloaded instead |
| Source CurseForge, pairing `size` or `manual` | Needs a key: the files are not proven identical |
| Source CurseForge only | Needs a key |

D6. **A missing key counts like an outage for proven pairs.** `install` already takes the other platform's identical file
when one is down (`fallbackOpener`), and checks it against the locked `sha512`. That now also happens for `key_missing`, and
for `manual_download`, where the author refuses downloads through CurseForge's API but the same file is public on
Modrinth. The lock does not change. This helps Git and folder installs as well.

- `download_fallback` says "a platform is down" today. The message must name the real reason.
- When Modrinth fails too, the error stays the first one, so that the hint about the key is not lost.

D7. **Both sides learn early what needs a key.** `export packdex` and `import` list the entries that cannot be installed
without one, as `needs_key` in the JSON and one line of text. Those whose `distribution` is `false` are listed as
`manual`, since a key does not help. It is not a warning, so `--strict` does not stop: such a pack is not wrong. The
hint for the author is `packdex pair`, which can prove more pairs.

A `manual` entry cannot be installed straight from an archive: the jar has to be put in the pack's `jars/`, and an archive
is unpacked to a folder that is removed. `install` must then say to `import` it first.

## 6. Steps

One pull request each, in this order.

| # | Step | Size | Done when |
|---|---|---|---|
| 1 | Keep the executable bit in zips | S | `start.sh` with 0755 is 0755 in the server zip and in `server-overrides/`; jars stay 0644 |
| 2 | Export and import | M | The round trip of a pack with both platforms gives byte-identical `packdex.toml`, `packdex.lock`, `files/` and local jars, without a request |
| 3 | Proven pairs without a key | S | A CurseForge entry paired by `sha1` installs without a key; one paired by `size` still fails with `key_missing` |
| 4 | Install from an archive | M | Install, update from a replaced file, and a missing file are tested for both sides |

Step 3 does not depend on the others and can go first.

**Step 1.** `zipEntry` gets an `exec` field, set in `localFile.entry` from the file's mode. Entries from the download cache
never set it.

**Step 2.**

- `pkgio/export.go`: `TargetPackdex`; `reference` returns the installed record for every source but `local`; the
  exceptions of section 3 in `makePlan`, `decideBundle` and `routeOptions`.
- `pkgio/build.go`: `buildPackdex`. It reads the two files from `PackDir`, not from `ExportOptions.Lock`, which `app`
  fills with licenses that are not in the file.
- `pkgio/archive.go`: recognise `packdex.toml` before the other formats, find it inside one wrapping folder, and check
  paths again without that folder.
- New `pkgio/import_packdex.go`: `ReadPack(source, limits)`, which returns an `Imported`. `Import` calls it, and so does
  step 4. `Imported` gets the original bytes, and `File` an executable flag; `Write` uses both.
  `Import` must branch before it asks for the Modrinth platform.
- `needs_key` and `manual` (D7): one function over the lock in `pkgio`, used by `Report` and `app.ImportResult`.
- `cli`: the target in `export.go` and `pickers.go`; the help text, path prompt and output of `import`.
- `README.md`, `docs/` (export, import, exporting, importing), SPEC 6.5 and a new 6.7, `just skill`.

**Step 3.**

- `app/app.go`: `fallbackOpener.Open` also goes on for `key_missing` and `manual_download`. `platformDown` itself stays as it
  is, since the license lookup and `site` use it too.
- `app/install.go`: `fallback` remembers the reason, for the message.
- SPEC 3.4 or 4.3 (the fallback is not described there now), `docs/` (install, credentials for CurseForge).

**Step 4.**

- `app/install.go`: an archive in `packSource`, `namedSource` and `findSource`. It must reach `install.Install` with the
  unpacked folder as `PackDir`, since local jars are read from there.
- `install/state.go`: `OriginArchive`, version 2, reading version 1.
- `spec/schemas/state.schema.json` and its example, SPEC 4.2 and 9, `docs/` (install, servers), `just skill`.

## 7. Tests

- Golden file for the zip, and two exports with identical bytes.
- Round trip of a pack with comments, a pin, a dependency-only entry, an entry of each source, each pairing value, an
  optional entry, an executable script and `options.txt`.
- The imported copy of a pack with both platforms gives the same `.mrpack` and CurseForge zip, byte for byte, as the original.
- Each row of the table in section 5, with and without a key, and `needs_key` and `manual` for each.
- A client and a server entry with the same path export; a `local` entry with `redistribute = false` stops.
- Import and install with a transport that fails on any request, for a pack with only `local` entries.
- Refused: a newer `format`, no lock, a stale lock, `..` and link entries, a missing local jar, a local jar with another
  hash, two packs in one zip, each other pack format given to `install`.
- `.packdex/local.toml` in an archive is refused, at the root and inside a wrapping folder.
- A version 1 state updates; a version 2 state parses against the schema.
- A script test: export, import, install, change the pack, export over the old file, `install` with no argument.

## 8. Risks

- **An export that cannot be read back.** A file over 1 MiB that compresses better than 200:1 passes the export and fails
  the import. As built, every export stores such a file unpacked, and `export packdex` refuses a pack over the other limits.
- **Local jars count as redistributed** even when the archive goes to one friend. The warning stays; the person who exports
  decides.
- **Secrets in `url` entries.** `packdex.toml` goes in as it is, with any token in a URL's query. Git has the same problem.
  The docs should say so.

## 9. Not planned

- **An offline archive with every mod in it.** SPEC 6.3 would have to allow every jar, which most larger packs fail.
- **`install https://.../pack.zip`.** An https argument means Git now. It would need rules for redirects, size and
  updates. It is the most useful next step if hosts without Git ask for it, and nothing here stands in its way.
- **Signing.** The lock's hashes protect the downloads, not the archive itself. Use a trusted channel.

## 10. To confirm

1. **References only (D1).** The alternative is the offline archive of section 9.
2. **Step 4 belongs to this.** Without it the format is only for authors, and `state.json` stays at version 1.
3. **`manual_download` falls back too (D6).** The same file is public on Modrinth, and nothing is redistributed.
   Bundling stays refused (SPEC 6.3). The alternative is to respect the CurseForge setting everywhere.
