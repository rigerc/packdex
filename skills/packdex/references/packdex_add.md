# packdex add

Add mods, resource packs or shaders

Add projects by slug, ID, mr: or cf: reference, Modrinth, CurseForge or GitHub URL,
direct https file URL, or the path of a local jar.

Without a reference and with prompts allowed, packdex asks what to look for and
which of the hits to add.

With --missing, name nothing: packdex looks for the projects that provide the mods
that jars in the pack need and it lacks. A project is added only after its file was
read and does bring the mod.

```
packdex add <ref...> [flags]
```

### Options

```
      --asset string            GitHub: glob matching the release asset
      --channel string          least stable release type: release, beta or alpha
      --dry-run[=true|false]    show what would change and write nothing
      --force[=true|false]      accept declared incompatibilities and unmet loader or Minecraft requirements
  -h, --help[=true|false]       help for add
      --missing[=true|false]    add the projects that provide mods that jars in the pack need
      --optional[=true|false]   players may turn it off
      --pack string             use this pack of the workspace, by its folder name in packs/
      --pin string              exact version number, version ID or file ID
      --side string             override the side: both, client or server
      --source string           modrinth, curseforge or github; switches an existing entry
      --tag string              GitHub: release tag
      --type string             mod, resourcepack or shader
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

