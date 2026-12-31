# packdex site

Write a web page for a pack, or a site that compares several

Write a web page that shows what a pack is about and lists its mods, what they
need, and the config files it ships with their settings.

With several packs it also writes a front page that lists every project with the
packs that have it, and compares two packs or two versions of one.

The page goes into the folder website in the pack. To publish it, upload that
folder to any web host. A site with several packs belongs to none of them, so
name a folder for it with --output.

The name, version, summary and pack settings, such as the recommended memory, come
from packdex.toml, and the descriptions, icons and categories of the projects from
Modrinth and CurseForge. The page shows the settings in config files, so keep
passwords and tokens out of files/. The lock must be up to date.

```
packdex site [pack folder...] [flags]
```

### Options

```
  -h, --help[=true|false]   help for site
      --open[=true|false]   show the page in your browser
      --output string       folder for the page (default: website in the pack; needed for several packs)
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

