---
title: packdex init
description: Start a new pack
---

```sh
packdex init [dir] --minecraft 1.21.1
```

Creates `packdex.toml`, `packdex.lock`, the `files/` and `jars/` folders and
`.gitignore` lines, which also keep `.env` files out of Git. It never overwrites a pack. In a terminal it asks for what
no flag gave, and offers the Minecraft versions Mojang publishes, plus the
NeoForge releases of the chosen line, to pick from. The newest Minecraft version
that NeoForge has a release for is preselected. When the lists cannot be
reached, the Minecraft version is asked as text and the NeoForge version is
picked for you.

The NeoForge version is picked for you: the newest release for the requested
Minecraft version, from the NeoForge maven, or from a table built into packdex
when the maven cannot be reached (a note says so). A line with no release yet
is an error; pass `--loader-version` to pin one.

| Flag | Meaning |
|---|---|
| `--minecraft` | Minecraft version (required) |
| `--loader-version` | NeoForge version (default: the newest for `--minecraft`) |
| `--name` | Pack name. Default: the folder name |
| `--pack-version` | Pack version. Default `0.1.0` |
