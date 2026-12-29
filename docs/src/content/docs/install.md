---
title: Installation
description: How to install packdex
---

packdex has no published packages or releases yet. Build it from source with Go
1.26.10 or newer.

## From a clone

```sh
git clone https://github.com/rigerc/packdex
cd packdex
make build        # writes dist/packdex, with the version from Git
```

Copy `dist/packdex` to a folder on your `PATH`. With
[Just](https://just.systems/), `just build` writes `bin/packdex` and
`sudo just install` copies it to `/usr/local/bin`.

On Windows, without Make:

```sh
go build -o packdex.exe ./cmd/packdex
```

## Shell completion

```sh
packdex completion bash|zsh|fish|powershell
```

Run `packdex completion <shell> --help` to see how to load it.

## Git

`install` from a Git URL and `diff` need `git` on your `PATH`.
