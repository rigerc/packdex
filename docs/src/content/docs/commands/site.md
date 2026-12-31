---
title: packdex site
description: Write a web page for a pack, or a site that compares several
---

```sh
packdex site
packdex site --open
packdex site one two --output my-website
```

Writes a web page that shows what a pack is about and lists its mods, resource
packs, shaders and config files. The page searches and filters, and shows which
mods need which.

It goes into the folder `website` in the pack. Open `index.html` there, or let
`--open` show it in your browser. To publish the page, upload the whole folder to
a web host. Run the command again after you change the pack, and upload the folder
again. `--output` names another folder. See
[publishing a page](/packdex/guides/publishing-a-page/).

The name, version and `summary` come from `packdex.toml`. Descriptions, icons and
categories come from Modrinth, and for projects that are only on CurseForge from
ModDex. Icons load from those sites when someone opens the page.

## Pack settings

The page also shows what else `packdex.toml` says about the pack. The recommended
memory for players stands at the top, and **Pack settings** opens the rest:

- `authors` and `license`
- memory and JVM flags for players and for servers, from `[java.client]` and
  `[java.server]`
- the other Minecraft versions in `accept_minecraft`
- whether players also get the server mods, from `server_mods_on_client`

Settings that you leave out are not shown. The page never uses the settings of
your own computer in `.packdex/local.toml`.

## Config files

The tab **Config files** shows which mods your pack configures. Each file in
`config`, `defaultconfigs` and `serverconfig` is listed under its mod, with a mark
if only the client or the server gets it. Open a file to see its settings. In the
list of mods, **Configured by the pack** leaves only the mods with config files.

packdex finds the mod by the name of the file or its folder, such as
`config/create-client.toml` for Create. Files that fit no mod, or several, are under
"Not matched to a mod".

Comments are left out, since they are mostly the mod's own documentation. The page
cannot tell which settings you changed. Very long files and quests are only named.
Scripts and everything else are under **Other files**, by name only.

## Several packs

With two or more pack folders, packdex writes a front page and a folder with a
page for each pack, in the order you name them. Such a site belongs to none of the
packs, so name a folder for it with `--output`. In a terminal, packdex asks for it.

The front page lists every project once with the packs that have it. Choose a
pack and then "Compare with" to see what only one of them has, which versions
differ, and what is the same. A table on top compares the settings of both. The address keeps the choice, so you can share it.
To compare two versions of one pack, name a folder with each version.

Projects are matched by their page on Modrinth or CurseForge, by the file, or by
the ID that a mod gives itself, never by name. Where packdex cannot tell whether
two versions differ, the page says so.

A page's folder comes from the name of the pack. When two packs have the same
name, the later one gets its version added.

## Good to know

- New packs keep `website/` out of Git. In an older pack, add it to `.gitignore`.
- Each run replaces the site in the output folder, also the pages of packs that
  you no longer name.
- The lock must be up to date. Run `packdex install` first if it is not.
- The settings in config files become public with the page, also those of files
  that only the server gets. packdex does not look for passwords or tokens in them.
- The page shows no file names of mods. Jars and packs in `files/` are only counted.
- packdex asks without your Modrinth token, so details of private projects do not
  end up on the page. Their names in `packdex.lock` do, and so do links to the
  repositories of mods from GitHub, also private ones.
- Without an answer from Modrinth nothing is written.
- An `index.html` that packdex did not write is never replaced. Other files in the
  folder stay.
