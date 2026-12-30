# packdex launcher link

Link an existing launcher instance to this pack

Link an existing instance to this pack for packdex play. The link is kept in
.packdex/local.toml, which is not for Git. Memory and JVM flags of the instance
stay as they are; packdex says when they differ from the pack's.

```
packdex launcher link <launcher> <instance> [flags]
```

### Options

```
  -h, --help[=true|false]   help for link
```

### Options inherited from parent commands

```
      --catalog string      where to look projects up: auto, moddex or direct
  -C, --dir string          run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]   print one JSON object on stdout
  -y, --yes[=true|false]    accept every prompt
```

