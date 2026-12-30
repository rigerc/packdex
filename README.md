# Modbox

modbox is a command line tool that builds and maintains **NeoForge** modpacks
and exports them for Modrinth and CurseForge. A pack is a folder of plain files
that you keep in Git.

- `packdex.toml` lists what you want.
- `packdex.lock` records the exact files, with their hashes.
- `files/` holds configs and other files that are copied as they are.

It imports `.mrpack`, CurseForge zips and packwiz packs, installs into a client
or server folder, updates that folder without overwriting your edits, and
exports the pack again.

## Quick start

You need Go 1.27.5 or newer to build it.

```sh
git clone https://github.com/rigerc/packdex
cd modbox
make build                     # writes dist/modbox
```

Put `dist/modbox` on your `PATH`. Then start a pack:

```sh
modbox init my-pack --minecraft 1.21.1   # the newest NeoForge is picked
cd my-pack
modbox add jade               # by slug, ID or URL
modbox install                # into run/client
modbox export modrinth        # into dist/
```

Or start from a pack you already have:

```sh
modbox import ~/Downloads/pack.mrpack --to my-pack
```

Play a pack through a supported launcher (Prism, Pandora or cmd-launcher):

```sh
modbox launcher create prism my-pack   # or launcher link for an existing instance
modbox play                            # install the client side and start it
```

## Limits

- NeoForge only. Minecraft 1.20.1 or later. No Forge, Fabric or Quilt.
- modbox does not download Minecraft or NeoForge for the client. `modbox play`
  installs a pack into a launcher instance (Prism, Pandora or cmd-launcher) and
  asks the launcher to fetch the game and start it. `run server` installs the
  server's NeoForge for local testing.
- Pairing a mod's Modrinth and CurseForge files by size is probable, not
  proven. modbox says which entries are unproven. How often size pairing is
  right has not been measured yet (see `scripts/paircheck`).
- The CurseForge export for Minecraft 1.20.1 uses a loader ID that is not
  verified against the CurseForge app.
- Exports have not yet been checked by launching them in Prism, the Modrinth App
  or the CurseForge App. Test a pack before you publish it.

## CurseForge key

A CurseForge API key is **optional**. modbox ships without one. To read files
from CurseForge, get your own key from CurseForge and run
`modbox config set curseforge_api_key`, which saves it in your system's keyring,
or set `CURSEFORGE_API_KEY`. Never put a key in a file of the pack.

## Documentation

- [Configuration](CONFIG.md)
- [Installation](INSTALL.md)
- [Commands](docs/src/content/docs/commands)
- Guides: [importing](docs/src/content/docs/guides/importing.md),
  [exporting](docs/src/content/docs/guides/exporting.md),
  [servers](docs/src/content/docs/guides/servers.md)
- [Manifest reference](docs/src/content/docs/reference/manifest.md)
- [Format specification](spec/SPEC.md) and [JSON Schemas](spec/schemas)

## Credits

modbox can use [ModDex](https://moddex.gg) to find projects and to link a mod's
Modrinth and CurseForge pages. Ratings it shows are reviews from ModDex. modbox
is an independent project and is not made or endorsed by ModDex, Modrinth,
CurseForge or NeoForged. If ModDex is unavailable, modbox asks the platforms
directly.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md). `make check` runs every check.

The repository began as a CLI template. Its quality tooling was adapted from
[`rigerc/go-agentic-template`](https://github.com/rigerc/go-agentic-template);
that BSD-2-Clause license is kept in
[`third_party/go-agentic-template/LICENSE`](third_party/go-agentic-template/LICENSE).

## License

MIT, see [LICENSE](LICENSE).
