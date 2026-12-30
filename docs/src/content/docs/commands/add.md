---
title: packdex add
description: Add mods, resource packs or shaders
---

```sh
packdex add jade
packdex add mr:sodium cf:jei
packdex add https://modrinth.com/mod/sodium
packdex add https://github.com/owner/repo --asset '*neoforge*.jar'
packdex add ../builds/mymod.jar
```

A reference is a slug, an ID, `mr:` or `cf:` with either, a Modrinth,
CurseForge or GitHub URL, a direct `https` file URL, or the path of a local jar.
A local jar is copied into `jars/`. Required dependencies are added to the lock.
If a name matches several projects, a terminal asks which one.

| Flag | Meaning |
|---|---|
| `--type` | `mod`, `resourcepack` or `shader` |
| `--source` | `modrinth`, `curseforge` or `github`; on an existing entry, switches it |
| `--pin` | Exact version number, version ID or file ID |
| `--channel` | Least stable type allowed: `release`, `beta`, `alpha` |
| `--side` | `both`, `client` or `server` |
| `--optional` | Players may turn it off |
| `--tag`, `--asset` | GitHub release tag and asset glob |
| `--force` | Accept declared incompatibilities and unmet loader or Minecraft requirements |
| `--dry-run` | Show what would change and write nothing |

CurseForge downloads need your own [key](/packdex/configuration/). Some authors
do not allow third-party downloads; packdex then tells you what to download by
hand into `jars/`.
