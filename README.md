# packdex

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
packdex add --missing          # find mods that jars in the pack need and it lacks
packdex install                # into run/client
packdex export modrinth        # into dist/
packdex site --open            # a web page for the pack, into website/
```

To work on a pack in another folder, name it with `-C` (`--dir`):

```sh
packdex -C ~/packs/skyblock update --check
```

For several independent packs, start a **workspace** instead of one pack. It
keeps one Git repository with a pack per folder under `packs/`, with CI that
validates them all, and with instructions and a skill for coding agents:

```sh
packdex repo my-workspace     # then: packdex init my-workspace/packs/<name> --minecraft <version>
```

In a workspace, commands find the packs in `packs/` themselves. With several,
name one with `--pack <name>`, or packdex asks.

Or start from a pack you already have:

```sh
packdex import ~/Downloads/pack.mrpack --to my-pack
```

Recommend memory and JVM flags for the pack, or override them on your computer:

```sh
packdex java set --memory 8G -- -XX:+UseZGC   # stored in packdex.toml
packdex java set --local --memory 6G          # only here
```

`play` applies the client's settings to the launcher instance. `run server` starts
the server with the settings made with `--server`.

See how much memory a pack needs, estimated from its mods. `launcher create` and
`run server` use the estimate when no memory is set; `play` warns when the
instance has less:

```sh
packdex memory
```

Play a pack through a supported launcher (Prism, Pandora or cmd-launcher):

```sh
packdex launcher create prism my-pack   # or launcher link for an existing instance
packdex play                            # install the client side and start it
```

Or let packdex start the game itself, as an offline player (NeoForge on Linux
so far). It downloads Minecraft and the loader into a folder that all packs
share, accepts Minecraft's EULA once, and waits until the game ends:

```sh
packdex play --player Steve
```

## Limits

- NeoForge, Fabric or Quilt, one per pack. Minecraft 1.20.1 or later. No Forge.
- With a launcher, `packdex play` installs a pack into a launcher instance
  (Prism, Pandora or cmd-launcher) and asks the launcher to fetch the game and
  start it. Without a link, packdex downloads Minecraft, the loader and, when
  the exact version is missing, Eclipse Adoptium's Temurin JRE for NeoForge
  packs on Linux on x86-64 and starts the game itself, as an offline player:
  you still need to own Minecraft, there is no sign-in, and servers that check
  accounts, Realms and skins do not work. `run server` installs the server's
  loader for local testing.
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

- [Configuration](CONFIG.md)
- [Installation](INSTALL.md)
- [Commands](docs/src/content/docs/commands)
- Guides: [importing](docs/src/content/docs/guides/importing.md),
  [exporting](docs/src/content/docs/guides/exporting.md),
  [publishing a page](docs/src/content/docs/guides/publishing-a-page.md),
  [servers](docs/src/content/docs/guides/servers.md)
- [Manifest reference](docs/src/content/docs/reference/manifest.md)
- [Agent skill](skills/packdex/SKILL.md) for coding agents; see
  [Installation](INSTALL.md#agent-skill)
- [Format specification](spec/SPEC.md) and [JSON Schemas](spec/schemas)

## Credits

packdex can use [ModDex](https://moddex.gg) to find projects and to link a mod's
Modrinth and CurseForge pages. Ratings it shows are reviews from ModDex. packdex
is an independent project and is not made or endorsed by ModDex, Modrinth,
CurseForge, NeoForged, FabricMC or QuiltMC. If ModDex is unavailable, packdex asks the platforms
directly.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md). `make check` runs every check.

The repository began as a CLI template. Its quality tooling was adapted from
[`rigerc/go-agentic-template`](https://github.com/rigerc/go-agentic-template);
that BSD-2-Clause license is kept in
[`third_party/go-agentic-template/LICENSE`](third_party/go-agentic-template/LICENSE).

The icons in the desktop app are from [Lucide](https://lucide.dev); their license is
in [`third_party/lucide/LICENSE`](third_party/lucide/LICENSE).

## License

MIT, see [LICENSE](LICENSE).
