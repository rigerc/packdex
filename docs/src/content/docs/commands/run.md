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
or timeout exits 8 and shows the crash report reasons. `--yes` never accepts
Minecraft's EULA; set `accept_eula = true` in your own `config.toml` or use
`--accept-eula`. Mods running on the server do not receive packdex credentials.
