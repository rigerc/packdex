# packdex search

Search for projects that fit the pack

```
packdex search [query] [flags]
```

### Options

```
  -h, --help[=true|false]   help for search
      --limit int           most results to show (default 10)
      --pack string         use this pack of the workspace, by its folder name in packs/
      --source string       modrinth, curseforge or github
      --type string         mod, resourcepack or shader (default "mod")
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

