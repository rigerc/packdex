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

## Memory and JVM flags

An instance made with `packdex launcher create` gets the memory and JVM flags
that [`packdex java`](/packdex/commands/java/) shows for the client. `create`
writes them into the instance's own settings in the launcher, and `play` updates
them when they change, also with `--frozen`. When the pack no longer sets one,
`play` switches it off in the instance.

What you change in the launcher stays, one field at a time, and `play` warns that
it differs (`java_kept`). To end the warning, keep your value for this pack with
[`packdex java set --local`](/packdex/commands/java/#on-one-computer), or put the
pack's value back in the launcher.

An instance that you linked with `launcher link` is never changed: `play` only
warns when it differs.

Prism overwrites these settings while it is open. `play` then warns
(`java_not_applied`) and starts with the old ones; quit Prism and play again.
Pandora may stay open. Prism and Pandora set both memory sizes together: when the
pack sets one, the other gets the launcher's default.

Pandora adds its global JVM flags to those of the instance, so an empty list of
flags does not switch the global ones off.

### When no memory is set

`play` never changes the memory by itself then. It warns (`memory_low`) when the
instance has less than the [estimate](/packdex/commands/memory/) for the pack,
and shows how to change it.

## Account

The launcher keeps the account, Java and the game process. packdex never reads
account files or passes offline-name options.
