---
title: packdex install
description: Install or update a game folder
---

```sh
packdex install
packdex install --side server --to /srv/mc
packdex install https://github.com/you/my-pack --ref v1.2.0
packdex install ~/Downloads/my-pack-1.0.0-packdex.zip
```

Inside a pack folder the target is `run/<side>`, or the folder last given with
`--to`. With a Git URL, a pack folder or a
[packdex archive](/packdex/guides/exporting/#packdex-archives) the current folder
is the target, and a folder installed that way updates with no argument. In your own pack, changed
entries are resolved first. The loader itself is not installed.

A mod from CurseForge needs your own [key](/packdex/configuration/), unless the
lock proves that Modrinth has the identical file (`packdex ls` shows the pairing
`sha1` or `fingerprint`). packdex then downloads that one and says so.

| Flag | Meaning |
|---|---|
| `--side` | `client` or `server`. Default: as installed, else `client` |
| `--to` | Game folder |
| `--ref` | Tag, branch or commit of a Git source |
| `--frozen` | Fail instead of updating a stale lock |
| `--force` | Accept declared incompatibilities and unmet loader or Minecraft requirements |
| `--dry-run` | Show what would change |
| `--overwrite` | Replace files you edited |

See [servers](/packdex/guides/servers/) for how your edits are kept, and
[default options](/packdex/guides/default-options/) for `options.txt`.
