# Packdex workspace

A local-first Git workspace for managing multiple independent [Packdex](https://github.com/rigerc/packdex) projects.

**This workspace starts empty.** It contains no example packs, default Minecraft versions, shared mod lists, or workspace inventory/configuration file.

## Prerequisites

- Git
- [Packdex](https://github.com/rigerc/packdex) installed and available as `packdex`
- Bash (Linux/macOS; on Windows, use Git Bash or WSL)
- A supported Java runtime for the Minecraft version you choose

Check the Packdex repository for its current supported Minecraft versions and loaders, installation instructions, and launcher support. Packdex supports NeoForge, Fabric and Quilt, but not Forge.

## Create your first pack

From the workspace root:

```bash
packdex init packs/my-pack --minecraft <minecraft-version>
cd packs/my-pack
packdex add <mod-id>
packdex install
```

The workspace includes executable Bash scripts for pack discovery, validation, and site generation. Run them from any working directory; each script locates the workspace relative to its own file.

Replace the placeholders with a version and mod ID you choose. This workspace does not select versions or mods on your behalf.

Commit the whole project folder, so the lock and your files under `files/` travel together:

```bash
git add packs/my-pack
git commit -m "Add my-pack"
```

## Workspace conventions

- Every direct child of `packs/` containing `packdex.toml` is an independent Packdex project.
- Each project owns its own `packdex.toml`, `packdex.lock`, mods, Minecraft version, and loader configuration.
- There is no workspace-level configuration or pack registry.
- Routine work should use Packdex commands directly. The scripts here only cover genuinely repeated operations.

Discover projects:

```bash
./scripts/list-packs.sh
```

## Common operations

Run these commands from the relevant pack directory, or add `--pack <name>` anywhere else in the workspace:

```bash
packdex add <mod-id>
packdex remove <mod-id>
packdex install
packdex update
packdex diff
packdex export modrinth
```

See [pack management](docs/pack-management.md) for more detail.

## Client installation

- **Prism Launcher:** from the pack folder, create a linked instance the first time and start it after that:

  ```bash
  cd packs/my-pack
  packdex launcher create prism my-pack   # or launcher link for an existing instance
  packdex play
  ```

- **Official Minecraft Launcher:** follow [the manual workflow](docs/client-installation.md). Do not assume Packdex has native official-launcher integration.

## Server deployment

Install a pack into a dedicated server directory:

```bash
cd packs/my-pack
packdex install --side server --to /path/to/server-directory
```

See [server deployment](docs/server-deployment.md) before updating a live server.

## Packdex site

Use Packdex's built-in site feature through the ready-made script:

```bash
./scripts/build-site.sh website
```

It discovers every pack and generates a single-project site or multi-pack comparison site as appropriate. For a one-off page:

```bash
packdex site packs/my-pack --open
```

The optional `website/` output can be published with GitHub Pages. Review generated content before making it public. See [site publishing](docs/site-publishing.md).

## Ready-made scripts

| Script | Purpose |
|---|---|
| `scripts/list-packs.sh` | List discovered projects |
| `scripts/validate-workspace.sh` | Validate all projects |
| `scripts/build-site.sh` | Generate the Packdex site |
| `scripts/rebuild-site.sh` | Build the site when packs changed; the Git hooks run it |

Scripts are executable and use Bash. They locate the workspace relative to their own file, so they can be run from another working directory.

## Git hooks

Unless it was made with `packdex repo --no-hooks`, the workspace has hooks in `.githooks/` that rebuild `website/` after a commit, pull or rebase that changes `packs/`. Turn them on once in each clone:

```bash
git config core.hooksPath .githooks
```

See [site publishing](docs/site-publishing.md#rebuild-on-pack-changes).

## GitHub automation

The repository includes a validation workflow and, when it was made with `packdex repo --pages`, a Pages deployment workflow. They install a pinned Packdex build through `.github/actions/setup-packdex`; `packdex repo` filled in the ref. Re-run it with `--pin <tag-or-commit>` to change the pin. See [automation](docs/automation.md).

## Coding agents

`AGENTS.md` explains this workspace to coding agents; add what is specific to your packs. Unless it was made with `packdex repo --no-skills`, the workspace also holds the packdex skill in `.agents/skills/packdex/` and `.claude/skills/packdex/`. After updating packdex, run `packdex repo --update-skills` here and commit the result.

## Documentation

- [Getting started](docs/getting-started.md)
- [Pack management](docs/pack-management.md)
- [Client installation](docs/client-installation.md)
- [Server deployment](docs/server-deployment.md)
- [Automation](docs/automation.md)
- [Packdex site publishing](docs/site-publishing.md)

## License

Packdex, Minecraft, the mod loaders, mod platforms, and third-party mods are separate projects with their own licenses and terms. The license of this workspace and of the packs in it is the owner's choice.
