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

[credentials]
curseforge_api_key = "your own key"
```

| Setting | Default | Meaning |
|---|---|---|
| `java_paths` | empty | Java programs to try first for `run server`, as absolute paths |
| `accept_eula` | `false` | Accept Minecraft's EULA for `run server` without the flag |
| `launchers.<name>.command` | on `PATH` | List: program and leading arguments for the launcher, such as `["flatpak", "run", "org.prismlauncher.PrismLauncher"]` |
| `launchers.<name>.dir` | system launcher folder | Launcher data folder, an absolute path |
| `catalog` | `auto` | Where to look projects up: `auto` uses ModDex and falls back to the platforms, `moddex` fails instead of falling back, `direct` never calls ModDex |
| `cache_dir` | `packdex` in the user cache folder | Downloads and cached responses |
| `concurrency` | `8` | Parallel downloads, 1 to 32 |
| `curseforge_api_key` | none | Your own CurseForge API key |
| `moddex_token` | none | A ModDex token |
| `github_token` | none | A GitHub token, for a higher GitHub rate limit |

The credential settings go in the `[credentials]` table. All of them are optional.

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
packdex config set curseforge_api_key   # asks without showing it
packdex config set catalog ""           # remove a setting
packdex config get catalog
packdex config list                     # secrets show as "set"
```

The environment variables `CURSEFORGE_API_KEY`, `MODDEX_TOKEN` and
`GITHUB_TOKEN` win over the file. The flag `--catalog` wins for one run.

The file's [JSON Schema](https://github.com/rigerc/packdex/blob/main/spec/schemas/config.schema.json) helps editors.

## Per pack, per computer

`.packdex/local.toml` in a pack folder remembers the game folders given with
`install --to` and the `[launcher]` instance linked by `packdex launcher link`
or `create`. It is not for Git. See the
[schema](https://github.com/rigerc/packdex/blob/main/spec/schemas/local.schema.json).
