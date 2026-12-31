# packdex update

Move entries to their newest versions

```
packdex update [key...] [flags]
```

### Options

```
      --check[=true|false]          only list updates; exit 7 when there are any
      --drop-missing[=true|false]   with new versions: remove entries that have no file for them
      --force[=true|false]          accept declared incompatibilities and unmet loader or Minecraft requirements
  -h, --help[=true|false]           help for update
      --loader-version string       move the pack to this loader version, or latest
      --minecraft string            move the pack to this Minecraft version, with the newest loader for it
      --pack string                 use this pack of the workspace, by its folder name in packs/
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

