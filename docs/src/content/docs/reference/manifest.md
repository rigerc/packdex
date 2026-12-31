---
title: Manifest reference
description: The fields of packdex.toml
---

`packdex.toml` is the file you edit. Unknown fields are errors. The full rules
are in the [specification](https://github.com/rigerc/packdex/blob/main/spec/SPEC.md),
and there are [JSON Schemas](https://github.com/rigerc/packdex/tree/main/spec/schemas)
for every file. For completion in editors that use Taplo, put this first:

```toml
#:schema https://raw.githubusercontent.com/rigerc/packdex/main/spec/schemas/manifest.schema.json
```

```toml
format = 1
name = "My Pack"
version = "0.1.0"
minecraft = "1.21.1"

[loader]
name = "neoforge"
version = "21.1.200"

[mods]
jade = {}
sodium = { side = "client" }
```

## Top level

| Field | Required | Notes |
|---|---|---|
| `format` | yes | `1`, `2` to use `accept_minecraft`, or `3` to use `java` |
| `name`, `version` | yes | Used in export file names |
| `minecraft` | yes | An exact release, 1.20.1 or later |
| `accept_minecraft` | no | Other Minecraft versions whose files will do, see below |
| `loader.name`, `loader.version` | yes | Name is `neoforge`, `fabric` or `quilt`. For NeoForge on 1.20.1 the version is like `47.1.106`, without `1.20.1-` |
| `summary`, `authors`, `license` | no | Pack metadata |
| `server_mods_on_client` | no | `true` installs server-only mods on the client too, see below. Default: `false` |
| `targets` | no | `modrinth` and/or `curseforge`. Accepted, but no command reads it yet |
| `sources.prefer` | no | Platforms tried for an entry, in order. Default: Modrinth, then CurseForge |
| `java.client`, `java.server` | no | Recommended memory and JVM flags, see below |
| `mods`, `resourcepacks`, `shaders` | no | Key to entry |

A key is lower case letters, digits, `-` and `_`, at most 64 characters, and
unique across the three tables. Without a `modrinth` or `curseforge` field the
key is used as the project slug.

## Files for other Minecraft versions

Many mods for 1.21.1 are only marked for 1.21. List the versions you accept,
the most preferred first:

```toml
format = 2
minecraft = "1.21.1"
accept_minecraft = ["1.21"]
```

A file for the pack's own version always goes first, even if it is older or on
the other platform. `packdex` warns when it uses another one, `packdex ls` shows
which entries have one, and `packdex update` returns to an exact file when there
is one. A mod whose jar says that it does not run on the pack's version is still
refused.

## Server-only mods in singleplayer

Some mods, mostly world generation, are marked as server-only, so a client
install leaves them out. A singleplayer world runs its server inside the client
and does not have them then. To give them to clients too:

```toml
server_mods_on_client = true
```

It goes above the first table, such as `[loader]`. It counts for `install`,
`play`, `export` and the checks for missing mods. A mod with its own
`side = "server"` still stays off the client.

## Memory and JVM flags

```toml
format = 3

[java.client]
memory = "10G"
min_memory = "512M"
flags = ["-XX:+UseZGC", "-XX:+ZGenerational"]

[java.server]
memory = "8G"
```

| Field | Meaning |
|---|---|
| `memory` | Maximum heap, a whole number and `M` or `G`, from `64M` to `1024G` |
| `min_memory` | Starting heap, not more than `memory` |
| `flags` | Extra JVM flags. An empty list means no flags |

All fields are optional. [`packdex java set`](/packdex/commands/java/) writes
them, and players can override each one on their computer. Changing them does not
make the lock stale.

Since packs are shared, only the forms `-XX:+Name`, `-XX:-Name` and
`-XX:Name=number` are allowed. Flags that can run a program, load code or use a
file are refused, and so are flags for the heap size.

## Entries

`{}` means: the newest release for this Minecraft version and loader.

These fields choose the file. Changing one makes the lock stale.

| Field | Meaning |
|---|---|
| `source` | `modrinth`, `curseforge`, `github`, `url` or `local` |
| `modrinth`, `curseforge` | Project ID or slug, if it differs from the key |
| `pin` | Exact version number, Modrinth version ID or CurseForge file ID |
| `channel` | Least stable type allowed: `release` (default), `beta`, `alpha` |
| `repo`, `tag`, `asset` | For `github`. `asset` is a glob that matches one release asset; without it the release needs exactly one jar |
| `url`, `sha512` | For `url`: an HTTPS download and its hash |
| `path` | For `local`: a file under `jars/` |
| `ignore_dependencies` | Declared dependencies to ignore, by key, slug or mod ID: they are not added, and an exact version demanded of them does not count. Declared incompatibilities still do |

These say how the file is used.

| Field | Default | Meaning |
|---|---|---|
| `side` | detected | `both`, `client` or `server`. Resource packs and shaders are `client` |
| `optional` | `false` | Marked optional in exports |
| `default` | `true` | With `optional`: whether it starts on. `install` follows it |
| `redistribute` | by license | See [exporting](/packdex/guides/exporting/) |

## Other files in the pack

`files/common/`, `files/client/` and `files/server/` are copied to the game
folder as they are. A file in `client` or `server` replaces the same one in
`common`. Symlinks are refused.

`packdex.lock` is written by packdex. Commit both files and do not edit the lock.
