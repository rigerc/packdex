# packdex java unset

Remove the memory and JVM flags of one side

```
packdex java unset [flags]
```

### Options

```
  -h, --help[=true|false]     help for unset
      --local[=true|false]    change .packdex/local.toml, for this computer only
      --server[=true|false]   change the server side instead of the client
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
      --pack string             use this pack of the workspace, by its folder name in packs/
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

