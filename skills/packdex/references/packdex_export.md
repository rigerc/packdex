# packdex export

Build a pack file for Modrinth, CurseForge, a server or packdex

Build a pack file into dist/. A packdex archive holds packdex.toml, packdex.lock, files/
and local jars, for packdex import and install. Other mods are downloaded by whoever installs it.

```
packdex export [modrinth|curseforge|server|packdex] [flags]
```

### Options

```
      --check[=true|false]    report only; write nothing
  -h, --help[=true|false]     help for export
      --pack string           use this pack of the workspace, by its folder name in packs/
      --strict[=true|false]   treat license and pairing warnings as errors
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

