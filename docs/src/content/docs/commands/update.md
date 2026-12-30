---
title: packdex update
description: Move entries to their newest versions
---

```sh
packdex update
packdex update jei
packdex update --check
```

Without a key, every entry is updated. Pinned entries and entries with a GitHub
`tag` are left alone. `--check` writes nothing and exits with 7 when there are
updates. `--force` accepts declared incompatibilities and unmet loader or
Minecraft requirements.
