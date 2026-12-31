# packdex audit

Report risks: delisted, incompatible, missing mods, unpaired, licenses, disclosures

```
packdex audit [flags]
```

### Options

```
  -h, --help[=true|false]     help for audit
      --pack string           use this pack of the workspace, by its folder name in packs/
      --strict[=true|false]   fail when anything is found
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

