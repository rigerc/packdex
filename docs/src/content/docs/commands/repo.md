---
title: packdex repo
description: Create a workspace for several packs
---

```sh
packdex repo [dir] [--pin <ref>] [--pages]
```

Writes a workspace: a Git folder that holds several independent packs under
`packs/`. The template is built into packdex, so it works offline. The folder
holds no pack; create one with `packdex init packs/<name> --minecraft <version>`.

It never overwrites a file. Files that already exist are kept and reported as
skipped; `.gitignore` and `.gitattributes` only gain missing lines, and the setup
action gets a new ref when you give `--pin`. Running the same command again
changes nothing. It is refused inside a pack, and `git init` is
skipped when the folder or one above it already has `.git`.

| Flag | Meaning |
|---|---|
| `--pin <ref>` | The packdex tag or commit that CI installs. Default: this packdex's version |
| `--pages` | Also add the GitHub Pages workflow, which publishes |
| `--no-ci` | Write no GitHub Actions workflows |
| `--no-git` | Do not run `git init` |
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
