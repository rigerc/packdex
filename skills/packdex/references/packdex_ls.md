# packdex ls

List the entries of the pack

```
packdex ls [flags]
```

### Options

```
  -h, --help[=true|false]   help for ls
      --pack string         use this pack of the workspace, by its folder name in packs/
      --side string         only entries of this side: client or server
      --type string         only this type: mod, resourcepack or shader
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

