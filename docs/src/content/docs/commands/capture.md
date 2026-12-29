---
title: packdex capture
description: Copy game changes back into the pack
---

```sh
packdex capture
packdex capture config/jei
```

Without a path, lists files that differ from `files/`. With paths, copies them
into the pack. `--side` is `client` (default) or `server`. The folder must have
been installed by packdex.
