---
title: packdex export
description: Build a file to publish
---

```sh
packdex export modrinth
packdex export curseforge --check
packdex export server --strict
```

Writes to `dist/`. `--check` reports only. `--strict` stops on license,
pairing and `options.txt` warnings. Without a target and with prompts allowed, packdex asks which
one to build.

A CurseForge zip recommends memory to players: the client's from
[`packdex java`](/packdex/commands/java/) as set in `packdex.toml`, else the
[estimate](/packdex/commands/memory/). A `.mrpack` cannot hold it.

See [exporting](/packdex/guides/exporting/).
