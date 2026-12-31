---
title: packdex repo
description: Create a workspace for several packs
---

```sh
packdex repo [dir] [--pin <ref>] [--pages] [--no-hooks]
```

Writes a workspace: a Git folder that holds several independent packs under
`packs/`. The template is built into packdex, so it works offline. The folder
holds no pack; create one with `packdex init packs/<name> --minecraft <version>`.

It never overwrites a file. Files that already exist are kept and reported as
skipped; `.gitignore` and `.gitattributes` only gain missing lines, the setup
action gets a new ref when you give `--pin`, and the agent skill changes with
`--update-skills`. Running the same command again
changes nothing. It is refused inside a pack, and `git init` is
skipped when the folder or one above it already has `.git`.

| Flag | Meaning |
|---|---|
| `--pin <ref>` | The packdex tag or commit that CI installs. Default: this packdex's version |
| `--pages` | Also add the GitHub Pages workflow, which publishes |
| `--no-ci` | Write no GitHub Actions workflows |
| `--no-git` | Do not run `git init` |
| `--no-hooks` | Write no Git hooks that rebuild the site |
| `--no-skills` | Do not write the packdex skill for coding agents |
| `--update-skills` | Bring an existing packdex skill up to date |
| `--dry-run` | Show what would be created and write nothing |

Without `--pin`, the ref comes from the version of the running packdex. A dev or
dirty build has none: packdex warns, and CI fails at the setup step instead of
installing an unpinned packdex. Re-run the command with `--pin` in the workspace
to fill it in.

With prompts allowed (see [commands](/packdex/commands/)), packdex asks for the pin when
none was found, and whether to add the Pages workflow. It does not ask for what a
flag gave or the workspace already has. Without prompts, or with empty answers,
there is no pin and no Pages workflow.

The generated workflows validate every pack with `packdex install --frozen` and
`packdex export modrinth --check`; the Pages workflow publishes only for public
repositories.

## Git hooks

The hooks in `.githooks/` rebuild `website/` after a commit, a merge or pull, or
a rebase that changes `packs/`. It is your local copy of the site; the Pages
workflow publishes. The site is built from the working folder, so it also shows
changes that are not committed. A build that fails prints why and leaves the Git
operation as it is. Switching branches does not rebuild.

Git does not turn hooks on by itself. `packdex repo` does so in a repository that
it initializes. In an existing repository, and in every clone, run this once:

```sh
git config core.hooksPath .githooks
```

If the workspace is in a folder of the repository, give the path from the top,
such as `packs-ws/.githooks`; packdex prints it. With this setting Git no longer
runs the hooks in `.git/hooks`. packdex never changes a `core.hooksPath` that is
set already. On Windows, mark the hooks as executable before you commit them, so
they also run on Linux and macOS:

```sh
git add --chmod=+x .githooks scripts/*.sh
```

## Working on the packs

Commands find the packs in `packs/` from anywhere in the repository. Name one
with `--pack`; see [commands](/packdex/commands/#packs-in-a-workspace).

```sh
packdex add sodium --pack <name>
```

There is no list of packs to maintain: a folder directly under `packs/` with a
`packdex.toml` is a pack.

## Coding agents

The workspace has an `AGENTS.md` that explains its layout and rules to coding
agents, and the packdex skill in `.agents/skills/packdex/` and, for Claude Code,
`.claude/skills/packdex/`. Commit them, so everyone who works on the packs has
them.

A skill folder that is already there is kept as a whole. After you update
packdex, run `packdex repo --update-skills` in the workspace: it replaces changed
skill files, adds new ones and keeps other files in the folder. A skill folder
behind a symlink is left out with a warning.
