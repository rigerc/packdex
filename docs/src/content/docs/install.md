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
make install      # builds and installs both apps to ~/.local/bin
```

`make install` installs the CLI as `packdex` and the desktop app as
`packdex-desktop`. `PREFIX` defaults to `~/.local`; set it to install elsewhere,
for example `sudo make PREFIX=/usr/local install`. With
[Just](https://just.systems/), `just install` does the same (and `PREFIX` can
also be overridden, e.g. `sudo just PREFIX=/usr/local install`). Both install
commands build missing or out-of-date binaries before copying them.

On Linux, both also add the desktop app to the application menu: an entry in
`PREFIX/share/applications` and its icon in `PREFIX/share/icons`. `make uninstall`
and `just uninstall` remove these with the programs.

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
