# packdex java

Show and change the pack's memory and JVM flags

Show the memory and JVM flags that the pack recommends, for the client and the
server, and where each value comes from.

The pack's settings are in packdex.toml and go to everyone who uses the pack.
.packdex/local.toml overrides them on this computer, one field at a time; its
flags replace the pack's list.

Where no memory is set, launcher create and run server use the estimate of
packdex memory.

```
packdex java [flags]
```

### Options

```
  -h, --help[=true|false]   help for java
      --pack string         use this pack of the workspace, by its folder name in packs/
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

