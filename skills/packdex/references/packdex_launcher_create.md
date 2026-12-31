# packdex launcher create

Create a launcher instance for this pack

Create an instance with the pack's Minecraft and loader versions, without
overwriting anything, and link it to this pack for packdex play. The client
settings of packdex java are written into it, with the estimate of packdex memory
when the pack sets no memory.

```
packdex launcher create [launcher] [instance] [flags]
```

### Options

```
  -h, --help[=true|false]   help for create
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

