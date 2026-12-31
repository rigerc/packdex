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

## Moving to another Minecraft version

```sh
packdex update --minecraft 1.21.8 --check
packdex update --minecraft 1.21.8
packdex update --minecraft 1.21.8 --drop-missing
packdex update --loader-version latest
```

`--minecraft` changes the pack's version, picks the newest loader version for it and
finds a file for every entry. It is all or nothing: if entries have no file,
all of them are named and nothing is written. `--loader-version` sets the
loader version, alone or together with `--minecraft`. Either way every entry
that is not pinned moves to its newest file.

| Flag | Meaning |
|---|---|
| `--check` | Report what would change and what is in the way. Exits 7 when it would work and 4 when it would not |
| `--drop-missing` | Remove entries that have no file. Pinned entries, and entries that need a missing one, are never removed |
| `--force` | Accept jars that say they do not run on these versions |

To use files made for a nearby Minecraft version instead, see
[`accept_minecraft`](/packdex/reference/manifest/#files-for-other-minecraft-versions).
