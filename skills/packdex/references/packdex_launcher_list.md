# packdex launcher list

List the instances of a launcher

List the instances of a launcher. Without a name, the pack's linked launcher
is used, else prism. The linked instance is marked.

```
packdex launcher list [launcher] [flags]
```

### Options

```
  -h, --help[=true|false]   help for list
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

