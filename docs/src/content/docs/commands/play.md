---
title: packdex play
description: Install this pack and start the game
---

```sh
packdex play
packdex play --world MyWorld
packdex play --server example.org:25565
packdex play --prepare
```

## With a launcher

`play` installs the client side into the folder of the instance linked with
`packdex launcher link` or `packdex launcher create`, then asks the launcher to
start it. It stops without starting the game if the instance is running, if an
unmanaged instance has different versions, if installation fails, or if a jar in
the pack needs a mod that the pack lacks (`mod_missing`) or has in the wrong
version (`mod_version`), since the game would only stop at its "missing or
unsupported mods" screen. `packdex add --missing` looks for those mods. If the
launcher cannot tell whether the instance is running, `play` warns and continues.

With `--launcher <name>` you name the launcher instead. That must be the
launcher the pack is linked to. When no instance is linked and prompts are
allowed, packdex asks which one to link, or creates one; without prompts that is
an error.

| Flag | Meaning |
|---|---|
| `--world` | Start in this world |
| `--server` | Join this server address |
| `--launcher` | `packdex` for its own launcher, or the pack's linked launcher |
| `--frozen` | Fail instead of updating a stale lock |
| `--ignore-missing-mods` | Start although a jar needs a mod that the pack lacks; the problems become warnings |
| `--player` | The player's name for this run, instead of `player_name` |
| `--accept-eula` | Accept Minecraft's EULA |
| `--prepare` | Get everything to play without a network, and do not start |
| `--detach` | Return once the game has started |

The last four flags belong to packdex's own launcher and are refused with
another one.

## packdex's own launcher

Without a link, packdex starts the game itself, as an offline player:

```sh
packdex play --player Steve
```

So far this works for NeoForge packs on Linux on x86-64. For another pack, such
as Fabric or Quilt, `play` asks for a launcher instance as above, and with
prompts allowed asks to link one.

The pack is installed into `run/client`, or the folder a previous
`install --to` recorded, and Minecraft and NeoForge are put into a folder that
all packs share: `$XDG_DATA_HOME/packdex/game` when that is an absolute path,
else `~/.local/share/packdex/game`, on macOS
`~/Library/Application Support/packdex/game` and on Windows
`%LocalAppData%\packdex\game`. The folder `.packdex` in the game folder of the
pack holds the record of the running or last game and its output, `game.log`.
While packdex runs, a log over 64 MB loses its middle and keeps its start and
end. One pack is prepared at a time; another one waits and says so.

Java goes into that shared folder too, under `java/`. When the exact major
version that Minecraft needs is not installed, packdex downloads Eclipse
Adoptium's Temurin JRE for this system, checks its published SHA-256 and unpacks
it there. Later starts reuse it without a network, and `--prepare` downloads it
once so that play afterwards needs no connection. Without a connection, `play`
says which Java version needs downloading, and that `java_paths` in
[`config.toml`](/packdex/configuration/) can name an installed Java instead.

`play` needs Minecraft's EULA accepted once: with `--accept-eula`, with
`accept_eula = true` in `config.toml`, or when you answered yes earlier. The
answer is remembered in the shared game folder, not in the pack. When the player
has no name, `play` asks for one and saves it as
[`player_name`](/packdex/configuration/) in `config.toml`; `--player` names one
for this run only.

`play` waits until the game ends, unless `--detach` returns once it has started.
A game that ends at an error screen is `game_failed`, with its reasons, the
crash report, the log and its last lines. When the report identifies a mod, the
reasons name it as `Suspected mod: <modid> (<jar>)`. Ctrl+C stops the game. While the game
runs, `play` and `install` refuse the game folder.

`--prepare` downloads and installs everything without starting the game, so that
`packdex play` afterwards needs no network at all.

### What an offline player cannot do

You still need to own Minecraft. There is no sign-in, so servers that check
accounts, Realms and skins do not work, and another name is another player on
servers that do not check.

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

With packdex's own launcher, the memory is what the pack sets, or the
[estimate](/packdex/commands/memory/) when nothing is set.

### When no memory is set

For a launcher instance, `play` never changes the memory by itself then. It
warns (`memory_low`) when the instance has less than the
[estimate](/packdex/commands/memory/) for the pack, and shows how to change it.

## Account

A launcher keeps the account, Java and the game process. packdex never reads
account files or passes offline-name options to a launcher.
