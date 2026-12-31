---
title: packdex rm
description: Remove entries
---

```sh
packdex rm <key...>
```

Removes entries from `packdex.toml`, and dependencies that nothing else needs.
An entry that something still needs stays in the lock. If a jar in the pack
requires a mod that is now gone, packdex warns. CurseForge entries that wait for
an API key do not get in the way; they stay unlocked. Alias: `remove`.

Without keys and with prompts allowed, packdex asks which entries to remove.
Give the keys, or run with `--no-input`, to skip the question.
