# packdex config set

Change a setting; "" removes it

Change a setting. Credentials are saved in the system keyring, never in a file.
Leave out the value of a credential to type it at a hidden prompt or pipe it
in, which keeps it out of the shell history. With prompts allowed, packdex asks
for any other key or value that is left out.
For java_paths and launchers.<name>.command, give one item per argument.

```
packdex config set [key] [value...] [flags]
```

### Options

```
  -h, --help[=true|false]   help for set
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

