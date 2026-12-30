---
title: packdex site
description: Write a web page for a pack, or a site that compares several
---

```sh
packdex site
packdex site ~/packs/my-pack --output public
packdex site packs/one packs/two
```

Writes a web page that shows what a pack is about and lists its mods, resource
packs, shaders and config files. The page searches and filters, and shows which
mods need which. It goes to `dist/site/` in the pack, or to the folder given with
`--output`. Put the files in that folder on any web host.

The name, version and `summary` come from `packdex.toml`. Descriptions, icons and
categories come from Modrinth, and for projects that are only on CurseForge from
ModDex. Icons load from those sites when someone opens the page.

## Several packs

With two or more pack folders, packdex writes a front page and a folder with a
page for each pack, in the order you name them. Without `--output` they go to
`dist/site/` in the current folder.

The front page lists every project once with the packs that have it. Choose a
pack and then "Compare with" to see what only one of them has, which versions
differ, and what is the same. The address keeps the choice, so you can share it.
To compare two versions of one pack, name a folder with each version.

Projects are matched by their page on Modrinth or CurseForge, by the file, or by
the ID that a mod gives itself, never by name. Where packdex cannot tell whether
two versions differ, the page says so.

A page's folder comes from the name of the pack. When two packs have the same
name, the later one gets its version added.

## Good to know

- Each run replaces the site in the output folder, also the pages of packs that
  you no longer name.
- The lock must be up to date. Run `packdex install` first if it is not.
- The page lists the paths of the files in `files/`, never their contents. It
  shows no file names of mods. Jars and packs in `files/` are only counted.
- packdex asks without your Modrinth token, so details of private projects do not
  end up on the page. Their names in `packdex.lock` do, and so do links to the
  repositories of mods from GitHub, also private ones.
- Without an answer from Modrinth nothing is written.
- An `index.html` that packdex did not write is never replaced. Other files in the
  folder stay.
