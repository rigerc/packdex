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

Without references and with prompts allowed, packdex asks what to look for,
then which of the hits to add. Use `packdex search` or give a reference to skip
the questions.

The output says which entry needs each new dependency, and lists optional
dependencies that the pack does not have; those are never added by themselves.
packdex also reads what the jars require of each other and warns when a mod is
missing or has the wrong version. Local, GitHub and URL jars have no other
source of dependencies, so add what the warning names yourself. To silence it,
put the mod ID in the entry's
[`ignore_dependencies`](/packdex/reference/manifest/).

## Finding missing mods

```sh
packdex add --missing --dry-run
packdex add --missing
```

Platform pages are often incomplete, so a jar can need a mod that nothing in the
pack provides. `add --missing` takes no references. For each mod ID that the
warnings name, it searches Modrinth and CurseForge, resolves the first few hits
for this pack, reads their jars, and keeps only the projects that really bring
that mod in a version the requirements accept. packdex never guesses from a name.

- One such project is added, and what it needs in turn is checked again.
- Several: a terminal asks which; without one, they are listed and nothing is
  added. Add the one you want by its `mr:` or `cf:` reference.
- None: the mod is listed as still missing.

`--dry-run` only reports what was found. `--channel` and `--force` apply to the
projects that are added.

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
| `--missing` | Add the projects that provide mods that jars in the pack need |

CurseForge downloads need your own [key](/packdex/configuration/). Some authors
do not allow third-party downloads; packdex then tells you what to download by
hand into `jars/`.
