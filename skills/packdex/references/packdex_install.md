# packdex install

Install or update an instance or server

Install or update a game folder. Inside a pack folder the target is run/<side>,
or the folder last given with --to. With a Git URL, a pack folder or a
packdex archive the current folder is the target; a folder installed that way
updates with no argument.

```
packdex install [git-url, folder or archive] [flags]
```

### Options

```
      --dry-run[=true|false]     show what would change
      --force[=true|false]       accept declared incompatibilities and unmet loader or Minecraft requirements
      --frozen[=true|false]      fail instead of updating a stale lock
  -h, --help[=true|false]        help for install
      --overwrite[=true|false]   replace files you edited
      --pack string              use this pack of the workspace, by its folder name in packs/
      --ref string               tag, branch or commit of a Git source
      --side string              client or server (default: as installed, else client)
      --to string                game folder to install into
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

