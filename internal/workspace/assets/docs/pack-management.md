# Pack management

Each directory directly under `packs/` that contains `packdex.toml` is treated as an independent Packdex project.

## Create

```bash
packdex init packs/<name> --minecraft <minecraft-version>
```

## Add, remove, install, update

Run from the project directory, or add `--pack <name>` anywhere else in the workspace:

```bash
packdex add <mod-id>
packdex remove <mod-id>
packdex install
packdex update
packdex diff
```

Check the CLI help for the exact flags supported by your installed Packdex version:

```bash
packdex --help
```

## Import

Packdex documents import support for supported modpack archive formats and project formats. Follow the current Packdex import guide rather than manually copying generated or resolved dependency state.

## Export

From the project directory, use the export target you need:

```bash
packdex export modrinth
packdex export curseforge
packdex export server
packdex export packdex       # one zip for packdex import
```

Use `--check` to validate export readiness without producing a distributable artifact. Review Packdex warnings and redistribution permissions before publishing.

## Git

Commit each project folder under `packs/`, so its manifest, lock and `files/` stay together. Review lockfile changes when dependencies are updated. Do not add a separate workspace inventory or duplicate mod list.
