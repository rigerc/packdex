# packdex site

Write a web page that shows what a pack is about and lists its mods

Write a web page that shows what a pack is about and lists its mods, what they
need, and the paths of its config files.

The page is a folder of plain files for any web host. Its name, version and
summary come from packdex.toml, and the descriptions, icons and categories of
the projects from Modrinth and CurseForge. It never shows the contents of config
files. The lock must be up to date.

```
packdex site [pack folder] [flags]
```

### Options

```
  -h, --help[=true|false]   help for site
      --output string       folder for the page (default: dist/site in the pack)
```

### Options inherited from parent commands

```
      --catalog string      where to look projects up: auto, moddex or direct
      --json[=true|false]   print one JSON object on stdout
  -y, --yes[=true|false]    accept every prompt
```

