---
title: packdex play
description: Install into the linked launcher instance and start it
---

```sh
packdex play
packdex play --world MyWorld
packdex play --server example.org:25565
```

`play` installs the client side into the folder of the instance linked with
`packdex launcher link` or `packdex launcher create`, then asks the launcher to
start it. It stops without starting the game if the instance is running, if an
unmanaged instance has different versions, if installation fails, or if a jar in
the pack needs a mod that the pack lacks (`mod_missing`) or has in the wrong
version (`mod_version`), since the game would only stop at its "missing or
unsupported mods" screen. `packdex add --missing` looks for those mods. If the
launcher cannot tell whether the instance is running, `play` warns and continues.

When no instance is linked and prompts are allowed, packdex asks which one to
link, or creates one. Without prompts that is an error.

| Flag | Meaning |
|---|---|
| `--world` | Start in this world |
| `--server` | Join this server address |
| `--frozen` | Fail instead of updating a stale lock |
| `--ignore-missing-mods` | Start although a jar needs a mod that the pack lacks; the problems become warnings |

The launcher keeps the account, Java and the game process. packdex never reads
account files or passes offline-name options.
