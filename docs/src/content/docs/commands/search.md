---
title: packdex search
description: Search for projects
---

```sh
packdex search "storage" --limit 5
```

Inside a pack, results are filtered by its Minecraft version, and for mods by
NeoForge. Without a query and with prompts allowed, packdex asks for one. Ratings, when shown, are reviews from [ModDex](https://moddex.gg).

| Flag | Meaning |
|---|---|
| `--type` | `mod` (default), `resourcepack` or `shader` |
| `--limit` | Most results to show. Default 10 |
