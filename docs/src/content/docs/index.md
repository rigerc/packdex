---
title: packdex
description: Build and maintain NeoForge, Fabric and Quilt modpacks for Modrinth and CurseForge.
---

packdex is a command line tool that builds and maintains **NeoForge**, **Fabric** and **Quilt** modpacks
and exports them for Modrinth and CurseForge. A pack is a folder of plain files
that you keep in Git.

- `packdex.toml` lists what you want.
- `packdex.lock` records the exact files, with their hashes.
- `files/` holds configs and other files that are copied as they are.

It imports `.mrpack`, CurseForge zips, packwiz packs and its own archives,
installs into a client or server folder, updates that folder without overwriting
your edits, and exports the pack again.

## Quick start

You need Go 1.27.5 or newer to build it.

```sh
git clone https://github.com/rigerc/packdex
cd packdex
make build                     # writes dist/packdex
```

Put `dist/packdex` on your `PATH`. Then start a pack:

```sh
packdex init my-pack --minecraft 1.21.1   # or --loader fabric, --loader quilt
cd my-pack
packdex add jade               # by slug, ID or URL
packdex install                # into run/client
packdex export modrinth        # into dist/
packdex site --open            # a web page for the pack, into website/
```

Or start from a pack you already have:

```sh
packdex import ~/Downloads/pack.mrpack --to my-pack
```

## Limits

- NeoForge, Fabric or Quilt, one per pack. Minecraft 1.20.1 or later. No Forge.
- With a launcher, `packdex play` installs a pack into a launcher instance
  (Prism, Pandora or cmd-launcher) and asks the launcher to fetch the game and
  start it. Without a link, packdex downloads Minecraft and the loader for
  NeoForge packs on Linux on x86-64 and starts the game itself, as an offline
  player: you still need to own Minecraft, there is no sign-in, and servers that
  check accounts, Realms and skins do not work. `run server` installs the
  server's loader for local testing.
- Pairing a mod's Modrinth and CurseForge files by size is probable, not
  proven. packdex says which entries are unproven. How often size pairing is
  right has not been measured yet (see `scripts/paircheck`).
- The CurseForge export for Minecraft 1.20.1 uses a loader ID that is not
  verified against the CurseForge app.
- Exports have not yet been checked by launching them in Prism, the Modrinth App
  or the CurseForge App. Test a pack before you publish it.

## CurseForge key

A CurseForge API key is **optional**. packdex ships without one. To read files
from CurseForge, get your own key from CurseForge and run
`packdex config set curseforge_api_key`, which saves it in your system's keyring,
or set `CURSEFORGE_API_KEY`. Never put a key in a file of the pack.

## Documentation

- [Configuration](/packdex/configuration/)
- [Installation](/packdex/install/)
- [Commands](/packdex/commands/)
- Guides: [importing](/packdex/guides/importing/),
  [exporting](/packdex/guides/exporting/),
  [publishing a page](/packdex/guides/publishing-a-page/),
  [servers](/packdex/guides/servers/)
- [Manifest reference](/packdex/reference/manifest/)
- [Format specification](https://github.com/rigerc/packdex/blob/main/spec/SPEC.md) and [JSON Schemas](https://github.com/rigerc/packdex/tree/main/spec/schemas)

## Credits

packdex can use [ModDex](https://moddex.gg) to find projects and to link a mod's
Modrinth and CurseForge pages. Ratings it shows are reviews from ModDex. packdex
is an independent project and is not made or endorsed by ModDex, Modrinth,
CurseForge, NeoForged, FabricMC or QuiltMC. If ModDex is unavailable, packdex asks the platforms
directly.

## Development

See [CONTRIBUTING.md](/packdex/contributing/). `make check` runs every check.

The repository began as a CLI template. Its quality tooling was adapted from
[`rigerc/go-agentic-template`](https://github.com/rigerc/go-agentic-template);
that BSD-2-Clause license is kept in
[`third_party/go-agentic-template/LICENSE`](https://github.com/rigerc/packdex/blob/main/third_party/go-agentic-template/LICENSE).

The icons in the desktop app are from [Lucide](https://lucide.dev); their license is
in [`third_party/lucide/LICENSE`](https://github.com/rigerc/packdex/blob/main/third_party/lucide/LICENSE).

## License

MIT, see [LICENSE](https://github.com/rigerc/packdex/blob/main/LICENSE).
