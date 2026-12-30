---
title: packdex pin
description: Hold an entry at one version
---

```sh
packdex pin jei
packdex pin jei 19.21.0.247
packdex pin jei --remove
```

Without a version, the current one is pinned. A GitHub entry is pinned by its
release tag. `--remove` releases the pin without changing the version; run
`update` for that. Without a key and with prompts allowed, packdex asks which entry. `url` and `local` entries are always exact.
