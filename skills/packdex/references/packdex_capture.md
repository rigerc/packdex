# packdex capture

Copy files changed in the game back into the pack

Copy files changed in the game folder into files/. Without a path, only list
them; with prompts allowed, packdex then asks which of them to copy.

```
packdex capture [path...] [flags]
```

### Options

```
  -h, --help[=true|false]   help for capture
      --side string         client (default) or server
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

