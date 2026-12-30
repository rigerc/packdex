---
title: packdex audit
description: Report risks
---

```sh
packdex audit
```

Reports delisted and archived projects, declared incompatibilities, unproven
pairings, missing or unrecognised licenses and ModDex disclosures. It says which
entries could not be checked against ModDex. `--strict` fails when anything is
found. It is not a security scan of the jars.

It also reports mods that a jar requires but that are missing from the pack
(`mod_missing`) or too old or too new (`mod_version`), which would stop the game
from starting. Mods inside other jars count. This needs every mod jar to have
been read once: if some were not, `audit` says so, and `packdex install`
followed by another `audit` completes the check.
