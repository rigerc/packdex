# packdex play

Install this pack and start the game

Install the client side of this pack and start the game.

A pack that is linked to a launcher instance with packdex launcher link or
create is installed into it, and the launcher starts it. The launcher owns the
account, Java and the game process. An instance that packdex created also gets
the client settings of packdex java, except where you changed them in the
launcher. When no memory is set and the instance has less than packdex memory
estimates, play warns and changes nothing.

Without a link, packdex starts the game itself, as an offline player: there is
no sign-in, you still need to own Minecraft, and servers that check accounts
refuse you. So far this works for NeoForge on Linux on x86-64; for other packs
packdex asks which instance to link. The pack is installed into run/client,
Minecraft and NeoForge into a folder that all packs share, and play waits until
the game ends. A pack that was played once starts again without a network. When
the exact Java version is not installed, play downloads Eclipse Adoptium's
Temurin JRE into the shared folder and reuses it afterwards.

```
packdex play [flags]
```

### Options

```
      --accept-eula[=true|false]           accept Minecraft's EULA
      --detach[=true|false]                return once the game has started
      --frozen[=true|false]                fail instead of updating a stale lock
  -h, --help[=true|false]                  help for play
      --ignore-missing-mods[=true|false]   start although a jar needs a mod that the pack lacks
      --launcher string                    packdex for its own launcher, or the pack's linked launcher
      --pack string                        use this pack of the workspace, by its folder name in packs/
      --player string                      the player's name for this run, instead of player_name
      --prepare[=true|false]               get everything to play without a network, and do not start
      --server string                      join this server address
      --world string                       start in this world
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

