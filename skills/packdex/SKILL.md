---
name: packdex
description: "Build and maintain NeoForge, Fabric and Quilt modpacks for Modrinth and CurseForge with the packdex CLI. Use when creating, importing, updating, auditing, installing, test-running or exporting a NeoForge, Fabric or Quilt modpack, when adding or removing mods, resource packs or shaders, or when a folder has packdex.toml or packdex.lock."
license: MIT
---

# packdex

Build and maintain NeoForge, Fabric and Quilt modpacks for Modrinth and CurseForge

## Notes

- Pass `--json` to get one JSON object on stdout: check `ok`, then read `data`, or `error.code` and `error.hint`. Progress goes to stderr.
- packdex prompts only in a terminal, and only what a flag, argument, environment variable or stdin can also supply. `--json`, `--yes`, `--no-input`, `PACKDEX_NO_INPUT` and `CI` hold prompts back; with prompts off a command fails fast and names what is missing. The EULA ask is never skipped by `--yes`.
- Use `-C <folder>` to work on a pack in another folder. Other relative paths in the command then start from that folder too.
- In a workspace, which has its packs in `packs/<name>/`, name the pack with `--pack <name>`; other relative paths stay as they are. Outside of a pack, a command without it uses the only pack, and fails with `pack_ambiguous` when there are several.
- Pass `--accept-eula` to `run server` only when the user has said that they accept the Minecraft EULA.
- Preview a change where the command allows it: `add --dry-run`, `install --dry-run`, `update --check`, `export --check`.
- Use `--force` and `--overwrite` only when the user agrees: they accept incompatibilities and replace edited files.
- Change entries with packdex commands. Do not edit `packdex.lock` by hand.
- Never put a credential in a command or a pack file. Let the user run `packdex config set curseforge_api_key`, which asks for the value.
- Exit codes: 0 success, 1 other failure, 2 wrong usage, 3 invalid or stale manifest or lock, 4 could not resolve, 5 network or platform failure, 6 integrity failure, 7 blocked by policy or updates found, 8 test server failed.

## Available Commands

- [`packdex add`](references/packdex_add.md) - Add mods, resource packs or shaders
- [`packdex audit`](references/packdex_audit.md) - Report risks: delisted, incompatible, missing mods, unpaired, licenses, disclosures
- [`packdex capture`](references/packdex_capture.md) - Copy files changed in the game back into the pack
- [`packdex completion`](references/packdex_completion.md) - Generate the autocompletion script for the specified shell
- [`packdex completion bash`](references/packdex_completion_bash.md) - Generate the autocompletion script for bash
- [`packdex completion fish`](references/packdex_completion_fish.md) - Generate the autocompletion script for fish
- [`packdex completion powershell`](references/packdex_completion_powershell.md) - Generate the autocompletion script for powershell
- [`packdex completion zsh`](references/packdex_completion_zsh.md) - Generate the autocompletion script for zsh
- [`packdex config`](references/packdex_config.md) - Read and change your settings
- [`packdex config get`](references/packdex_config_get.md) - Show one setting
- [`packdex config list`](references/packdex_config_list.md) - Show all settings; credentials are not printed
- [`packdex config path`](references/packdex_config_path.md) - Show where config.toml is
- [`packdex config set`](references/packdex_config_set.md) - Change a setting; "" removes it
- [`packdex diff`](references/packdex_diff.md) - Show a changelog of the lock since a commit (default HEAD)
- [`packdex export`](references/packdex_export.md) - Build a pack file for Modrinth, CurseForge, a server or packdex
- [`packdex import`](references/packdex_import.md) - Make a pack from a packdex archive, .mrpack, CurseForge zip or packwiz pack
- [`packdex info`](references/packdex_info.md) - Describe a project
- [`packdex init`](references/packdex_init.md) - Start a new pack
- [`packdex install`](references/packdex_install.md) - Install or update an instance or server
- [`packdex java`](references/packdex_java.md) - Show and change the pack's memory and JVM flags
- [`packdex java set`](references/packdex_java_set.md) - Change memory or JVM flags
- [`packdex java unset`](references/packdex_java_unset.md) - Remove the memory and JVM flags of one side
- [`packdex launcher`](references/packdex_launcher.md) - Find, link or create a launcher instance
- [`packdex launcher create`](references/packdex_launcher_create.md) - Create a launcher instance for this pack
- [`packdex launcher link`](references/packdex_launcher_link.md) - Link an existing launcher instance to this pack
- [`packdex launcher list`](references/packdex_launcher_list.md) - List the instances of a launcher
- [`packdex ls`](references/packdex_ls.md) - List the entries of the pack
- [`packdex memory`](references/packdex_memory.md) - Estimate how much memory the pack needs
- [`packdex pair`](references/packdex_pair.md) - Find the counterpart file on the other platform
- [`packdex pin`](references/packdex_pin.md) - Hold an entry at one version
- [`packdex play`](references/packdex_play.md) - Install into the linked launcher instance and start it
- [`packdex repo`](references/packdex_repo.md) - Create a workspace for several packs
- [`packdex rm`](references/packdex_rm.md) - Remove entries and the dependencies nothing else needs
- [`packdex run`](references/packdex_run.md) - Run the pack locally
- [`packdex run server`](references/packdex_run_server.md) - Install and start a local test server
- [`packdex search`](references/packdex_search.md) - Search for projects that fit the pack
- [`packdex site`](references/packdex_site.md) - Write a web page for a pack, or a site that compares several
- [`packdex update`](references/packdex_update.md) - Move entries to their newest versions
- [`packdex why`](references/packdex_why.md) - Show why an entry is in the pack

See [references/packdex.md](references/packdex.md) for root command flags.

Run `packdex --help` or `packdex <command> --help` for full usage details.
