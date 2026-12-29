---
title: packdex pair
description: Find the file on the other platform
---

```sh
packdex pair
packdex pair jei --file 5446009
```

Looks up entries whose pairing is `pending` or `size` again, or the one named.
`--file` sets the counterpart by hand with its Modrinth version ID or CurseForge
file ID. An exact pairing is never replaced.

| Pairing | Evidence |
|---|---|
| `sha1`, `fingerprint` | The same file on both platforms |
| `manual` | You chose it |
| `size` | Same size and matching details: probable, not proven |
| `pending` | Not looked up, or ambiguous |
| `none` | No counterpart |
