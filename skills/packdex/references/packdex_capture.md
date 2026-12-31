# packdex capture

Copy files changed in the game back into the pack

Copy files changed in the game folder into files/. Without a path, only list
them; with prompts allowed, packdex then asks which of them to copy.

The options.txt of the pack keeps its own choice of settings: only their values are
copied. Without one it gets every setting but private ones, such as the last server.

```
packdex capture [path...] [flags]
```

### Options

```
  -h, --help[=true|false]    help for capture
      --option stringArray   also copy these settings of options.txt, such as 'key_key.jei.*'
      --pack string          use this pack of the workspace, by its folder name in packs/
      --side string          client (default) or server
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

