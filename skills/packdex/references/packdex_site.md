# packdex site

Write a web page for a pack, or a site that compares several

Write a web page that shows what a pack is about and lists its mods, what they
need, and the paths of its config files.

With several packs it also writes a front page that lists every project with the
packs that have it, and compares two packs or two versions of one.

The page is a folder of plain files for any web host. Its name, version and
summary come from packdex.toml, and the descriptions, icons and categories of
the projects from Modrinth and CurseForge. It never shows the contents of config
files. The lock must be up to date.

```
packdex site [pack folder...] [flags]
```

### Options

```
  -h, --help[=true|false]   help for site
      --output string       folder for the pages (default: dist/site in the pack, or in the current folder for several)
```

### Options inherited from parent commands

```
      --catalog string      where to look projects up: auto, moddex or direct
      --json[=true|false]   print one JSON object on stdout
  -y, --yes[=true|false]    accept every prompt
```

