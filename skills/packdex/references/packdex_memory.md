# packdex memory

Estimate how much memory the pack needs

Estimate how much memory (maximum Java heap) the client and the server need, from
the number and size of the mods in packdex.lock. It is a rule of thumb: view
distance, players and single mods can need more.

launcher create and run server use the estimate when no memory is set, as far as
this computer allows. To set it yourself, use packdex java set --memory.

This command changes nothing.

```
packdex memory [flags]
```

### Options

```
  -h, --help[=true|false]   help for memory
      --pack string         use this pack of the workspace, by its folder name in packs/
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

