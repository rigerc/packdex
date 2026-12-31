# Memory for packs: plan

Status: built on 2026-12-31, except for the measurements in section 4. [SPEC.md](SPEC.md) wins where it differs.

packdex works out how much Java heap a pack needs from its lock, and uses that where nobody set the memory. It builds
on the settings of `packdex java`: `local.toml` wins over `packdex.toml`, and both win over the estimate.

## 1. Decisions

D1. **Estimate from the lock.** Every entry already has its size, type and side there, so the estimate needs no
network, no download and no start of the game. It is worked out on every use and never stored in the pack.
Measuring is for choosing the constants, not for run time: a client cannot be measured without an account.

D2. **Only the maximum heap.** No garbage collector flags and no starting heap.

D3. **The computer limits it.** The rest is for the system, the graphics driver and what Java uses outside the heap.
A computer that is too small gives a warning, never an error.

D4. **`play` changes nothing by itself** (decided by the maintainer). `launcher create` writes the estimate into the
instance it makes. When the pack has grown, `play` warns and names the command that raises the memory. That command
writes `memory` to `local.toml`, and `play` then applies it like any other setting.

D5. **No `[memory]` table.** `[java.client]` and `[java.server]` already hold what a pack maker recommends.
CurseForge's `recommendedRam` maps to `java.client.memory`.

## 2. Findings

- **`play` switches off what the pack no longer sets.** An estimate that `create` wrote looks like that. `estimated`
  in `[launcher]` tells them apart.
- **`-Xmx` before `user_jvm_args.txt` is not always harmless.** The last `-Xmx` wins, but `MaxRAMPercentage` has no effect
  beside one, and Java refuses to start with an `-Xms` above it. So the estimate is left out when that file or a
  variable sets the heap in any form.
- **`recommendedRam`** is not documented by CurseForge. Other tools and published packs use it as MiB. Whether the
  app applies it on install is unconfirmed.
- **Crash reports do not help with the constants.** They hold the used heap, but were mostly written while loading, and
  count garbage.

## 3. The constants are a guess

They fit common advice and the settings of real instances. Nobody has measured them:

| Mods | Jars | Client | Server |
|---|---|---|---|
| 72 | 99 MiB | 3.5 GiB | 2.5 GiB |
| 149 | 518 MiB | 5.5 GiB | 4 GiB |
| 297 | 645 MiB | 7.5 GiB | 5.5 GiB |
| 376 | 968 MiB | 9.5 GiB | 6.5 GiB |

Hosting guides give servers more than this, partly since they count players.

## 4. Open: measure them

Take at least eight packs from about 20 to 380 mods, on 1.20.1 and 1.21.1.

- *Server:* start it with `-Xlog:gc`, and once it is ready force a full collection with `jcmd <pid> GC.run`. The heap that is
  left is the live set. This needs someone who accepts the EULA.
- *Client:* the same, after ten minutes in a world. This needs an account.
- Wanted heap = live set ÷ 0.65, which leaves room for garbage. Every estimate should be 1.0 to 1.6 times that.

If no constants manage it, look at the outliers first: a short list of heavy mods may be enough. Record the numbers here.

## 5. Not included

- Memory in the exported server pack: hosts set it themselves.
- The number on the page made by `packdex site`.
