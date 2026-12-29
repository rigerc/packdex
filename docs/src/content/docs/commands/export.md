---
title: packdex export
description: Build a file to publish
---

```sh
packdex export modrinth
packdex export curseforge --check
packdex export server --strict
```

Writes to `dist/`. `--check` reports only. `--strict` stops on license and
pairing warnings. See [exporting](/packdex/guides/exporting/).
