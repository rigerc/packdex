---
title: packdex init
description: Start a new pack
---

```sh
packdex init [dir] --minecraft 1.21.1 --loader-version 21.1.200
```

Creates `packdex.toml`, `packdex.lock`, the `files/` and `jars/` folders and
`.gitignore` lines. It never overwrites a pack. In a terminal it asks for what
no flag gave.

| Flag | Meaning |
|---|---|
| `--minecraft` | Minecraft version (required) |
| `--loader-version` | NeoForge version (required) |
| `--name` | Pack name. Default: the folder name |
| `--pack-version` | Pack version. Default `0.1.0` |
