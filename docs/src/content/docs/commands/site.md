---
title: packdex site
description: Write a web page for a pack
---

```sh
packdex site
packdex site ~/packs/my-pack --output public
```

Writes a web page that shows what a pack is about and lists its mods, resource
packs, shaders and config files. The page searches and filters, and shows which
mods need which. It goes to `dist/site/` in the pack, or to the folder given with
`--output`. Put the files in that folder on any web host.

The name, version and `summary` come from `packdex.toml`. Descriptions, icons and
categories come from Modrinth, and for projects that are only on CurseForge from
ModDex. Icons load from those sites when someone opens the page.

- The lock must be up to date. Run `packdex install` first if it is not.
- The page lists the paths of the files in `files/`, never their contents. It
  shows no file names of mods. Jars and packs in `files/` are only counted.
- packdex asks without your Modrinth token, so details of private projects do not
  end up on the page. Their names in `packdex.lock` do, and so do links to the
  repositories of mods from GitHub, also private ones.
- Without an answer from Modrinth nothing is written.
- An `index.html` that packdex did not write is never replaced. Other files in the
  folder stay.
