# Modbox product identity

This document records the proposed product identity for the Packdex CLI rename.

## Name

- Product name: **Modbox**
- CLI executable: `modbox`
- Written form: `Modbox` in prose; `modbox` in commands, paths, and identifiers.
- Category descriptor: **Minecraft Modpack Manager**
- Primary tagline: **Build and manage Minecraft modpacks.**
- Supporting tagline: **Reproducible modpacks. Managed like software.**

## Product positioning

Modbox is a developer-first command-line tool for building, maintaining, and
distributing reproducible Minecraft modpacks.

A Modbox project is a version-controlled pack containing declarative
configuration, a lockfile recording exact resolved files and hashes, and
supporting files copied into the installation. Modbox manages the pack
lifecycle: importing, dependency resolution, installation, safe updates, and
export.

Modbox is not a Minecraft launcher, mod loader, or mod marketplace. It manages
the modpack project and integrates with supported launchers and distribution
platforms.

The current implementation targets NeoForge and Minecraft 1.20.1 or later.
The rename must not imply support for Forge, Fabric, or Quilt.

## Identity principles

1. **Organized** — pack configuration and supporting files have a predictable,
   version-controlled project structure.
2. **Reproducible** — the lockfile records exact files and hashes.
3. **Safe** — updates should preserve user edits in installation targets.
4. **Portable** — packs can be imported, installed, and exported across the
   supported ecosystem.
5. **Developer-first** — the CLI is the primary interface; it should feel like
   a dependable build and package-management tool.

## CLI and file naming

The intended public names are:

| Purpose | Modbox name |
| --- | --- |
| Executable | `modbox` |
| Manifest | `modbox.toml` |
| Lockfile | `modbox.lock` |
| User configuration directory | `modbox/` |
| Per-pack local state directory | `.modbox/` |
| Go module | `github.com/rigerc/modbox` |
| Main command package | `cmd/modbox/` |
| Build output | `dist/modbox` |

These are target names for the implementation migration, not a claim that the
repository has already been renamed.

External-service credentials remain named for their services. For example,
`CURSEFORGE_API_KEY`, `MODRINTH_TOKEN`, `MODDEX_TOKEN`, and
`GITHUB_TOKEN` should not be renamed to product-prefixed variables.

## Compatibility and migration policy

The rename should preserve existing Packdex projects and user data.

- Modbox should recognize legacy `packdex.toml` and `packdex.lock` files.
- If both legacy and new filenames exist, stop with an actionable error rather
  than guessing which files are authoritative.
- Provide an explicit migration command (proposed: `modbox migrate`) that
  validates before writing and reports the planned changes.
- Preserve dependency selections, lockfile contents and hashes, pack files,
  and installation state wherever possible.
- Detect the legacy user configuration and cache locations. Do not silently
  discard settings or credentials.
- Never print credential values in migration output or logs.
- Document the compatibility window and deprecation policy before removing
  legacy support.

Migration should be idempotent or clearly refuse to run a second time when the
target files already exist. Prefer an explicit dry-run mode.

## Scope of the implementation rename

The implementation change should audit and update, as applicable:

- Go module path and internal imports;
- command source directory, command names, help text, and error messages;
- manifest, lockfile, schema, example, and local-state names;
- user configuration and cache paths;
- Makefile, Justfile, GoReleaser, CI, release workflows, and build artifacts;
- shell completions, install instructions, and generated documentation;
- tests, fixtures, snapshots, and scripts;
- repository URLs and public-facing metadata where repository ownership permits.

Do not rename third-party identifiers, upstream project names, service-specific
environment variables, or historical references when doing so would make the
documentation inaccurate.

## CLI examples

The following illustrate the intended executable name and existing product
workflow. They are not a specification for adding or changing commands:

```sh
modbox init my-pack --minecraft 1.21.1
cd my-pack
modbox add jade
modbox install
modbox export modrinth
```

Existing command semantics should be preserved during the rename.

## Visual identity direction

The visual identity should combine the idea of a self-contained box with a
modular, voxel-like structure.

- Use a simple geometric box or modular cube mark.
- Ensure the mark works in monochrome and at small terminal and GitHub-avatar
  sizes.
- Prefer a restrained charcoal, stone-grey, and green palette.
- Use clean sans-serif typography for documentation and monospace typography
  for command examples.
- Avoid Minecraft game assets, characters, mobs, or marks that imply official
  endorsement.

The identity should communicate dependable developer tooling rather than a
launcher, game client, or mod marketplace.

## Repository description

> Build and manage reproducible Minecraft modpacks with a developer-first CLI.

## Out of scope

This identity decision does not itself:

- change the GitHub repository name or URL;
- claim trademark, domain, or package-name availability;
- add support for additional Minecraft loaders;
- change pack formats or dependency-resolution behavior;
- authorize a breaking migration without a compatibility path.
