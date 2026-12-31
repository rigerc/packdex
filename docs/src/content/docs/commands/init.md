---
title: packdex init
description: Start a new pack
---

```sh
packdex init [dir] --minecraft 1.21.1
```

Creates `packdex.toml`, `packdex.lock`, the `files/` and `jars/` folders and
`.gitignore` lines, which also keep `.env` files out of Git. It never overwrites a pack. In a terminal it asks for what
no flag gave, and offers the loaders, the Minecraft versions Mojang publishes
and the loader's releases to pick from. The newest Minecraft version that the
loader has a release for is preselected. When the lists cannot be reached, the
Minecraft version is asked as text and the loader version is picked for you.

`--loader` chooses between `neoforge` (the default), `fabric` and `quilt`:

```sh
packdex init my-pack --loader fabric --minecraft 1.21.1
```

The loader version is picked for you: the newest release for the requested
Minecraft version, from the list the loader's project publishes, or one built
into packdex when that cannot be reached (a note says so). A Minecraft version
with no release yet is an error; pass `--loader-version` to pin one.

A Quilt pack also takes mods made for Fabric, after any made for Quilt. In a pack
with QSL, mods that need Fabric API use the copy inside QSL.

| Flag | Meaning |
|---|---|
| `--minecraft` | Minecraft version (required) |
| `--loader` | Mod loader: `neoforge`, `fabric` or `quilt` (default `neoforge`) |
| `--loader-version` | Loader version (default: the newest for `--minecraft`) |
| `--name` | Pack name. Default: the folder name |
| `--pack-version` | Pack version. Default `0.1.0` |
