---
title: packdex run
description: Run the pack locally
---

```sh
packdex run server
packdex run server --check
```

`run server` installs the server side of the pack and its loader into `run/server`,
then starts the server with the right Java version. The console is passed
through; Ctrl+C stops the server cleanly.

| Flag | Meaning |
|---|---|
| `--check` | Use a fresh `run/check` folder, a free loopback port, stop when ready, and exit |
| `--accept-eula` | Accept Minecraft's EULA for this server |
| `--timeout` | With `--check`: how long to wait to become ready (default 5 minutes) |
| `--port` | Server port |
| `--frozen` | Fail instead of updating a stale lock |

The server counts as ready only when it logs `Done` with the help hint. A crash
or timeout exits 8 and shows the crash report reasons; when the report identifies
a mod, the reasons name it as `Suspected mod: <modid> (<jar>)`. `--yes` never accepts
Minecraft's EULA; set `accept_eula = true` in your own `config.toml` or use
`--accept-eula`. That setting also accepts the EULA for
[`play`](/packdex/commands/play/) with packdex's own launcher. Mods running on
the server do not receive packdex credentials.

## Memory and JVM flags

The server starts with the memory and JVM flags that
[`packdex java`](/packdex/commands/java/) shows for the server, with and without
`--check`. If no memory is set, it is the [estimate](/packdex/commands/memory/) for
the server. Other settings that are missing mean Java's own defaults.

packdex does not use the estimate when `user_jvm_args.txt`, `JAVA_TOOL_OPTIONS`,
`JDK_JAVA_OPTIONS` or `_JAVA_OPTIONS` sets a heap size, in any form.

`user_jvm_args.txt` in the server folder comes after them, so a value there wins.
That includes one the pack ships in `files/server`. packdex does not write
settings into this file.

With only `--min-memory` set, the maximum is the estimate, or the minimum when that
is higher.

Java does not start when `user_jvm_args.txt` selects another garbage collector
than the pack ("Multiple garbage collectors selected"), or a maximum below the
pack's minimum. Change the file, or replace the pack's settings on this computer:

```sh
packdex java set --local --server --                    # no JVM flags from the pack
packdex java set --local --server --min-memory 512M
```
