---
title: packdex java
description: Show and change the pack's memory and JVM flags
---

```sh
packdex java                                          # show what applies, and from where
packdex java set --memory 10G --min-memory 512M
packdex java set -- -XX:+UseZGC -XX:+ZGenerational    # JVM flags go after --
packdex java set --server --memory 8G
packdex java set --local --memory 6G                  # only on this computer
packdex java unset
```

A pack can recommend memory and JVM flags for the client and the server. They
are in [`packdex.toml`](/packdex/reference/manifest/#memory-and-jvm-flags), so
everyone who uses the pack gets them.

[`packdex play`](/packdex/commands/play/#memory-and-jvm-flags) applies the
client's settings, and
[`packdex run server`](/packdex/commands/run/#memory-and-jvm-flags) the
server's. Where no memory is set, `launcher create` and `run server` use the
[estimate](/packdex/commands/memory/).

`set` changes what you name and leaves the rest. JVM flags replace the whole
list. An empty value removes one setting, and `unset` removes all of one side.

| Flag | Meaning |
|---|---|
| `--memory` | Maximum heap, such as `10G` or `6144M` |
| `--min-memory` | Starting heap, such as `512M` |
| `--server` | Change the server side instead of the client |
| `--local` | Change `.packdex/local.toml` instead of `packdex.toml` |

## On one computer

Settings made with `--local` win over the pack's, one field at a time. Local
flags replace the pack's list; they are not added to it.

```sh
packdex java set --local --            # use no JVM flags here
packdex java set --local -- ""         # use the pack's flags again
packdex java set --local --memory ""   # use the pack's memory again
```

## Allowed flags

Packs come from strangers, so only `-XX:+Name`, `-XX:-Name` and
`-XX:Name=number` are allowed. Flags that can run a program, load code or use a
file are refused. So are heap sizes, such as `-Xmx` and
`-XX:MaxRAMPercentage`: use `--memory` and `--min-memory`. You can still set any
flag yourself in your launcher.

The first settings raise `packdex.toml` to `format = 3`, which older versions of
packdex cannot read. `unset` does not lower it.
