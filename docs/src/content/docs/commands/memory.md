---
title: packdex memory
description: Estimate how much memory the pack needs
---

```sh
packdex memory
packdex memory --json
```

```
client  about 9.5 GiB for 368 mods with 884 MiB of jars
server  about 5.5 GiB for 288 mods with 819 MiB of jars
This computer has 31.2 GiB and can give the game up to 23 GiB
The prism instance my-pack has 10 GiB
```

Works out the maximum Java heap for the client and the server from
`packdex.lock`: the number of mods each side installs, the size of their jars,
resource packs and shaders. It needs no network and changes nothing. The number
follows the pack, since it is never stored in `packdex.toml`.

**It is a rule of thumb**, not a measurement. View distance, the number of players
and single mods can need more.

## Where it is used

Only when neither the pack nor you [set the memory](/packdex/commands/java/):

| Command | What it does |
|---|---|
| [`launcher create`](/packdex/commands/launcher/) | Writes the estimate into the new instance, if the pack has mods and a current lock |
| [`run server`](/packdex/commands/run/#memory-and-jvm-flags) | Starts Java with it |
| [`play`](/packdex/commands/play/#when-no-memory-is-set) | Changes nothing. It warns when the instance has less |
| [`export curseforge`](/packdex/commands/export/) | Recommends it to players |

When the pack has grown, take over the new estimate with the command from the
warning of `play`:

```sh
packdex java set --local --memory 9728M    # only on this computer
packdex java set --memory 10G              # for everyone who uses the pack
```

## Small computers

`launcher create` and `run server` leave at least 3 GiB or a quarter of the memory
to the system, whichever is more, but use up to half of a very small computer. If the pack
needs more than that, they warn (`memory_low`) and use what there is. In a container the limit of
the container counts.
