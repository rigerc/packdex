---
title: packdex import
description: Make a pack from another one
---

```sh
packdex import [path] [--to folder]
```

Reads a [packdex archive](/packdex/guides/exporting/#packdex-archives), a Modrinth `.mrpack`, a CurseForge zip, or a packwiz folder or zip.
Without a path and with prompts allowed, packdex asks for it. See
[importing](/packdex/guides/importing/), also for packwiz packs with CurseForge
files when you have no API key.

The memory that a CurseForge zip recommends becomes the client's `memory` in
`packdex.toml`, which then has `format = 3`.
