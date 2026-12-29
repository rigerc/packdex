---
title: packdex rm
description: Remove entries
---

```sh
packdex rm <key...>
```

Removes entries from `packdex.toml`, and dependencies that nothing else needs.
An entry that something still needs stays in the lock. Alias: `remove`.
