# packdex install

Install or update an instance or server

Install or update a game folder. Inside a pack folder the target is run/<side>,
or the folder last given with --to. With a Git URL or pack folder the current
folder is the target; a folder installed that way updates with no argument.

```
packdex install [git-url or folder] [flags]
```

### Options

```
      --dry-run[=true|false]     show what would change
      --force[=true|false]       accept declared incompatibilities and unmet loader or Minecraft requirements
      --frozen[=true|false]      fail instead of updating a stale lock
  -h, --help[=true|false]        help for install
      --overwrite[=true|false]   replace files you edited
      --ref string               tag, branch or commit of a Git source
      --side string              client or server (default: as installed, else client)
      --to string                game folder to install into
```

### Options inherited from parent commands

```
      --catalog string      where to look projects up: auto, moddex or direct
      --json[=true|false]   print one JSON object on stdout
  -y, --yes[=true|false]    accept every prompt
```

