---
title: Configuration
description: packdex settings
---

packdex needs no configuration. Settings are per user, in `config.toml` in the
`packdex` folder of your system's config folder:

| System | Usual path |
|---|---|
| Linux | `~/.config/packdex/config.toml` |
| macOS | `~/Library/Application Support/packdex/config.toml` |
| Windows | `%AppData%\packdex\config.toml` |

`packdex config path` prints it.

```toml
format = 1
catalog = "auto"
concurrency = 8
```

| Setting | Default | Meaning |
|---|---|---|
| `java_paths` | empty | Java programs to try first for `run server` and `play`, as absolute paths |
| `accept_eula` | `false` | Accept Minecraft's EULA for `run server` and `play` without the flag |
| `player_name` | empty | The name `play` gives an offline player: 3 to 16 characters of A-Z, a-z, 0-9 and `_` |
| `launchers.<name>.command` | on `PATH` | List: program and leading arguments for the launcher, such as `["flatpak", "run", "org.prismlauncher.PrismLauncher"]` |
| `launchers.<name>.dir` | system launcher folder | Launcher data folder, an absolute path |
| `catalog` | `auto` | Where to look projects up: `auto` uses ModDex and falls back to the platforms, `moddex` fails instead of falling back, `direct` never calls ModDex |
| `cache_dir` | `packdex` in the user cache folder | Downloads and cached responses |
| `concurrency` | `8` | Parallel downloads, 1 to 32 |

Launcher settings use one of the names `prism`, `pandora` or `cmd-launcher`:

```toml
[launchers.prism]
command = ["prismlauncher"]
dir = "/home/you/.local/share/PrismLauncher"
```

The command is passed as a list, never through a shell. packdex removes its own
credentials from the launcher's environment and never passes account or offline
flags.

```sh
packdex config set concurrency 4
packdex config set catalog ""           # remove a setting
packdex config get catalog
packdex config list
```

The flag `--catalog` wins for one run.

The file's [JSON Schema](https://github.com/rigerc/packdex/blob/main/spec/schemas/config.schema.json) helps editors.

## Credentials

All of them are optional.

| Setting | Environment variable | Meaning |
|---|---|---|
| `curseforge_api_key` | `CURSEFORGE_API_KEY` | Your own CurseForge API key |
| `modrinth_token` | `MODRINTH_TOKEN` | A Modrinth personal access token, to use your own private or draft projects |
| `moddex_token` | `MODDEX_TOKEN` | A ModDex token |
| `github_token` | `GITHUB_TOKEN` | A GitHub token, for a higher GitHub rate limit |

```sh
packdex config set curseforge_api_key      # asks without showing it
packdex config set curseforge_api_key ""   # delete it
packdex config list                        # shows "set" and where it comes from
```

`config set` saves a credential in the system keyring: the macOS Keychain, the
Windows Credential Manager, or a Secret Service such as GNOME Keyring or KWallet
on Linux. packdex never writes one to a file. Where there is no keyring, as on
most servers and in CI, use the environment variable. It also wins over the
keyring.

Older versions kept credentials in a `[credentials]` table of `config.toml`.
packdex no longer uses them and warns until they are gone: `config set` saves the
credential in the keyring and removes it from the file. If the file was ever
committed or shared, get a new key from the service instead of moving the old one.

Public Modrinth projects need no token, and one does not raise Modrinth's rate
limit. Create it in your Modrinth account settings with only the scopes to read
projects and versions: packdex never writes to Modrinth. Modrinth ignores a token
that is wrong or has expired, so the private project is then "not found".

A private project you add is named in `packdex.toml`, and `packdex.lock` holds the
download URL of its file. Keep that in mind before you share the pack.

## Per pack, per computer

`.packdex/local.toml` in a pack folder remembers the game folders given with
`install --to` and the `[launcher]` instance linked by `packdex launcher link`
or `create`, with the Java settings packdex last wrote into it
(`[launcher.java]`, not for editing). Its `[java.client]` and `[java.server]` tables override the pack's
[memory and JVM flags](/packdex/commands/java/). It is not for Git. See the
[schema](https://github.com/rigerc/packdex/blob/main/spec/schemas/local.schema.json).
