---
title: Importing a pack
description: Make a packdex pack from an existing one
---

packdex imports NeoForge, Fabric and Quilt packs for Minecraft 1.20.1 or later from:

- a packdex archive, from `packdex export packdex` or a zip of a pack folder
- a Modrinth `.mrpack`
- a CurseForge modpack zip (needs your own [CurseForge key](/packdex/configuration/))
- a packwiz pack, as a folder or a zip (a key helps, but is
  [not required](#packwiz-packs-without-a-curseforge-key))

```sh
packdex import ~/Downloads/pack.mrpack
packdex import ~/Downloads/pack.zip --to my-pack
```

Without `--to`, the new folder is named after the pack. It must be empty or not
exist yet. A failed import leaves it as it was.

## What you get

| From | Becomes |
|---|---|
| packdex archive | The same pack, unchanged. Needs no network and no key |
| `.mrpack` | Files are looked up on Modrinth by hash. Unknown GitHub links become `github` entries, other links `url` entries. Overrides go to `files/`; unknown jars there become `local` entries |
| CurseForge zip | `curseforge` entries with the exact files; overrides as above |
| packwiz | `side`, `pin`, `option` and `acceptable-game-versions` carry over; other indexed files go to `files/common/` |

Exact versions are kept in `packdex.lock` without writing `pin`, except for
packwiz `pin = true`. The other formats do not say which mods you chose yourself and
which are only dependencies, so every entry is listed in `packdex.toml`.

Imported entries are often not yet matched with their file on the other
platform. Check with `packdex ls` before you export.

## packwiz packs without a CurseForge key

packwiz stores a hash of each CurseForge file. Without a key, packdex looks for
the same file on Modrinth and uses it, keeping the CurseForge IDs for exports.

Files that are not on Modrinth are written to `packdex.toml` with a `pin`, but
they cannot be locked. packdex lists them, and `packdex ls` shows them as not
locked. Until you deal with them, `add`, `update`, `install` and `export` stop.
Either:

- set a [key](/packdex/configuration/) and run `packdex install`, or
- remove them with `packdex rm`.

packdex has no counterpart for packwiz's descriptions of optional mods. It says
so when a pack has them.

## Limits

Packs for another loader or an older Minecraft are refused. Archives are limited
to 100,000 files, 4 GB unpacked and a 200:1 compression ratio per file.
