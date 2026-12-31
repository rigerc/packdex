---
title: Installation
description: How to install packdex
---

packdex has no published packages or releases yet. Build it from source with Go
1.27.5 or newer.

## From a clone

```sh
git clone https://github.com/rigerc/packdex
cd packdex
make build        # writes dist/packdex, with the version from Git
```

Copy `dist/packdex` to a folder on your `PATH`. With
[Just](https://just.systems/), `just build` writes `bin/packdex` and
`just install` copies it to `~/.local/bin`. To install it for all users, run
`sudo just PREFIX=/usr/local install`.

On Windows, without Make:

```sh
go build -o packdex.exe ./cmd/packdex
```

## Shell completion

```sh
packdex completion bash|zsh|fish|powershell
```

Run `packdex completion <shell> --help` to see how to load it.

## Agent skill

`skills/packdex` in the repository is a skill that teaches coding agents to use
packdex. Copy the folder to where your agent looks for skills. For Claude Code:

```sh
mkdir -p ~/.claude/skills
cp -R skills/packdex ~/.claude/skills/
```

`packdex repo` writes the skill into a new workspace, so you need no copy there.

## Git

`install` from a Git URL and `diff` need `git` on your `PATH`.
