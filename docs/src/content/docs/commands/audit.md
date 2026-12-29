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
