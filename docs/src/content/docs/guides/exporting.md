---
title: Exporting a pack
description: Build files for Modrinth, CurseForge, servers and other packdex users
---

```sh
packdex export modrinth      # .mrpack
packdex export curseforge    # CurseForge modpack zip
packdex export server        # zip with mods and server files
packdex export packdex       # the pack itself, for packdex import and install
packdex export modrinth --check   # report only, write nothing
```

Files go to `dist/` in the pack folder, named
`<name>-<version>-<target>`. The same input gives the same bytes. The lock must
be up to date; run `packdex install` if it is not.

## Bundled files

A file that the target platform cannot reference has to be put inside the
export, which means you redistribute it. packdex decides per entry:

| Condition | Result |
|---|---|
| `redistribute = false` | Stop |
| `redistribute = true` | Bundle |
| CurseForge does not allow third-party distribution | Stop |
| Local jar | Bundle, warn |
| All rights reserved | Stop |
| OSI-approved license, CC0, CC-BY or CC-BY-SA | Bundle |
| Anything else, or unknown license | Bundle, warn |

The first matching row wins. A stopped export lists every blocked entry and
writes nothing. `--strict` also stops on warnings. `dist/bundled.md` lists each
bundled file with its license and project link. This is a helper, not legal
advice: checking licenses is your job.

A CurseForge zip leaves out server-only entries, unless the manifest has
`server_mods_on_client = true`. A server zip holds `mods/`,
`files/common`, `files/server` and `bundled.md`. It does not contain the loader.
Every jar in it is redistributed, so the table applies to all of them.

## packdex archives

`packdex export packdex` puts the pack in one zip: `packdex.toml`,
`packdex.lock`, `files/` and local jars. Give it to a co-author or tester, who
runs `packdex import` on it and gets the same pack, comments included. A server
[installs it](/packdex/guides/servers/#from-one-file-without-git) without Git. It keeps
both platforms' files of each mod, so the copy exports to Modrinth and CurseForge
as yours does. A zip that you or GitHub made of a pack folder works too, as long
as it has no `.packdex/` folder.

- Other mods are not in it. They are downloaded when the pack is installed.
- Some mods from CurseForge need the other person's own
  [key](/packdex/configuration/). The export lists them. `packdex pair` can find
  the same files on Modrinth, which need none.
- Only local jars are redistributed, so only they follow the table above.
- `packdex.toml` goes in unchanged. Do not share an archive if a `url` in it
  holds a token.

## Before you publish

- If the pack has an `options.txt`, add a mod that protects the players' own
  settings. See [default options](/packdex/guides/default-options/).
- packdex warns about pairs that were matched by size only, or not yet looked
  up. Those two files may differ.
- The CurseForge loader ID for Minecraft 1.20.1 is unverified.
- Exports have not yet been checked by launching them in the launchers. Test
  yours.
