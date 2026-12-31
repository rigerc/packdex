# packdex play

Install into the linked launcher instance and start it

Install this pack into the launcher instance linked with packdex launcher link or
create, then ask the launcher to start it. The launcher owns the account,
Java and the game process. Without a link and with prompts allowed, packdex asks
which instance to link, or creates one.

An instance that packdex created also gets the client settings of packdex java,
except where you changed them in the launcher. When no memory is set and the
instance has less than packdex memory estimates, play warns and changes nothing.

```
packdex play [flags]
```

### Options

```
      --frozen[=true|false]                fail instead of updating a stale lock
  -h, --help[=true|false]                  help for play
      --ignore-missing-mods[=true|false]   start although a jar needs a mod that the pack lacks
      --pack string                        use this pack of the workspace, by its folder name in packs/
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

