# packdex java set

Change memory or JVM flags

Change the memory or JVM flags of one side. What you leave out stays as it is.

JVM flags go after -- and replace the whole list. Only -XX:+Name, -XX:-Name and
-XX:Name=number are allowed, and none that can run a program, load code or use a
file, since packs are shared. Use --memory for the heap size, not a flag.

An empty value removes one setting: --memory "", or -- "" for the flags. Nothing
after -- means no flags at all; with --local that switches off the pack's flags.

The first settings raise packdex.toml to format 3, which older versions of
packdex cannot read.

```
packdex java set [-- <JVM flag>...] [flags]
```

## Examples

```
  packdex java set --memory 10G --min-memory 512M
  packdex java set -- -XX:+UseZGC -XX:+ZGenerational
  packdex java set --local --memory 6G
  packdex java set --server --memory 8G
```

### Options

```
  -h, --help[=true|false]     help for set
      --local[=true|false]    change .packdex/local.toml, for this computer only
      --memory string         maximum heap, such as 10G or 6144M
      --min-memory string     starting heap, such as 512M
      --server[=true|false]   change the server side instead of the client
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

