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
unmanaged instance has different versions, or if installation fails. If the
launcher cannot tell whether the instance is running, `play` warns and continues.

| Flag | Meaning |
|---|---|
| `--world` | Start in this world |
| `--server` | Join this server address |
| `--frozen` | Fail instead of updating a stale lock |

The launcher keeps the account, Java and the game process. packdex never reads
account files or passes offline-name options.
