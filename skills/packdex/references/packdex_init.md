# packdex init

Start a new pack

Start a new pack. With prompts allowed, packdex asks for what no flag gave, and
offers the Minecraft versions Mojang publishes and the NeoForge releases of the
chosen line to pick from.

```
packdex init [dir] [flags]
```

### Options

```
  -h, --help[=true|false]       help for init
      --loader-version string   NeoForge version (default: the newest release for --minecraft)
      --minecraft string        Minecraft version, such as 1.21.1
      --name string             pack name (default: the folder name)
      --pack-version string     pack version (default 0.1.0)
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

