# packdex repo

Create a workspace for several packs

```
packdex repo [dir] [flags]
```

### Options

```
      --dry-run[=true|false]   show what would happen and write nothing
  -h, --help[=true|false]      help for repo
      --no-ci[=true|false]     write no GitHub Actions workflows
      --no-git[=true|false]    do not run git init
      --pages[=true|false]     also add the GitHub Pages workflow; it publishes
      --pin string             packdex tag or commit that CI installs (default: this packdex's version)
```

### Options inherited from parent commands

```
      --catalog string      where to look projects up: auto, moddex or direct
  -C, --dir string          run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]   print one JSON object on stdout
  -y, --yes[=true|false]    accept every prompt
```

