# Getting started

## 1. Install prerequisites

Install Git, Bash, and Packdex using the current instructions in the [Packdex repository](https://github.com/rigerc/packdex).

On Windows, use Git Bash or WSL for the documented shell commands.

## 2. Create a project

From the workspace root:

```bash
packdex init packs/<your-pack-name> --minecraft <minecraft-version>
```

Choose the project name and Minecraft version yourself. No project is pre-created by this workspace.

## 3. Add dependencies

```bash
cd packs/<your-pack-name>
packdex add <mod-id>
packdex install
```

Commit the project folder (`packs/<your-pack-name>`) to Git, so `packdex.toml`, `packdex.lock` and your files under `files/` travel together.

## 4. Add more projects

Repeat the initialization command with a different directory under `packs/`. Projects are independent and do not inherit dependencies or version settings from one another.

## 5. Validate everything

```bash
./scripts/validate-workspace.sh
```

The script treats an empty workspace as valid and fails when a project's lock is stale or its export is not ready. GitHub CI runs the same script; see [automation](automation.md).
