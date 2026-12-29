---
title: Importing a pack
description: Make a packdex pack from an existing one
---

packdex imports NeoForge packs for Minecraft 1.20.1 or later from:

- a Modrinth `.mrpack`
- a CurseForge modpack zip (needs your own [CurseForge key](/packdex/configuration/))
- a packwiz pack, as a folder or a zip

```sh
packdex import ~/Downloads/pack.mrpack
packdex import ~/Downloads/pack.zip --to my-pack
```

Without `--to`, the new folder is named after the pack. It must be empty or not
exist yet. A failed import leaves it as it was.

## What you get

| From | Becomes |
|---|---|
| `.mrpack` | Files are looked up on Modrinth by hash. Unknown GitHub links become `github` entries, other links `url` entries. Overrides go to `files/`; unknown jars there become `local` entries |
| CurseForge zip | `curseforge` entries with the exact files; overrides as above |
| packwiz | `side`, `pin` and `option` carry over; other indexed files go to `files/common/` |

Exact versions are kept in `packdex.lock` without writing `pin`, except for
packwiz `pin = true`. These formats do not say which mods you chose yourself and
which are only dependencies, so every entry is listed in `packdex.toml`.

Imported entries are often not yet matched with their file on the other
platform. Check with `packdex ls` before you export.

Packs for another loader or an older Minecraft are refused. Archives are limited
to 100,000 files, 4 GB unpacked and a 200:1 compression ratio per file.
