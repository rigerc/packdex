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
packdex add ~/old-pack/mods/*.jar
```

A reference is a slug, an ID, `mr:` or `cf:` with either, a Modrinth,
CurseForge or GitHub URL, a direct `https` file URL, or the path of a local jar.
A local jar is looked up on Modrinth, and on CurseForge if there is a key. If the
same file is there, the entry comes from that platform, at the version you gave,
and can be updated. Otherwise the jar is copied into `jars/`. Required dependencies are added to the lock.
If a name matches several projects, a terminal asks which one.

The output says which entry needs each new dependency, and lists optional
dependencies that the pack does not have; those are never added by themselves.
packdex also reads what the jars require of each other and warns when a mod is
missing or has the wrong version. Local, GitHub and URL jars have no other
source of dependencies, so add what the warning names yourself. To silence it,
put the mod ID in the entry's
[`ignore_dependencies`](/packdex/reference/manifest/).

Give many references to one `add` rather than running it for each: packdex then
asks Modrinth for them together. If some are wrong or have no file for the pack's
Minecraft version, it names all of those and adds nothing.

ModDex, which finds the matching file on the other platform, allows a limited
number of requests a minute. When a big `add` reaches the limit, packdex goes on
without ModDex and says so. Run `packdex pair` later to find what is missing, or
set a [`moddex_token`](/packdex/configuration/), which allows more.

| Flag | Meaning |
|---|---|
| `--type` | `mod`, `resourcepack` or `shader` |
| `--source` | `modrinth`, `curseforge` or `github`; on an existing entry, switches it. `local` keeps a given jar local without looking it up |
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
