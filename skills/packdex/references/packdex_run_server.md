# packdex run server

Install and start a local test server

Install the server side of this pack with its loader and start it, in run/server
or the server folder last given to install --to. With --check it starts a new
server in run/check, waits until it is ready, stops it and exits.

Java gets the memory and JVM flags of packdex java for the server, and the
estimate of packdex memory when no memory is set. The server folder's
user_jvm_args.txt comes after them, so its values win.

```
packdex run server [flags]
```

### Options

```
      --accept-eula[=true|false]   accept Minecraft's EULA
      --check[=true|false]         start a new server, stop it when it is ready, and exit
      --frozen[=true|false]        fail instead of updating a stale lock
  -h, --help[=true|false]          help for server
      --port int                   server port (with --check: default a free one)
      --timeout duration           with --check: how long the server may take to be ready (default 5m0s)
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

