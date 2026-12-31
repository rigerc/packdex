---
title: Commands
description: Flags and exit codes shared by all commands
---

```sh
packdex <command> [flags]
```

| Flag | Meaning |
|---|---|
| `--json` | Print one JSON object on stdout. Progress and warnings stay off stdout |
| `--catalog auto\|moddex\|direct` | Where to look projects up, for this run |
| `-C`, `--dir <path>` | Run as if started in this folder. The path of a `packdex.toml` stands for its folder |
| `--pack <name>` | Use this pack of the [workspace](#packs-in-a-workspace). Only for commands that work on a pack |
| `-y`, `--yes` | Skip optional prompts, keeping their defaults. Never accepts the Minecraft EULA |
| `--no-input` | Never prompt; fail instead, naming what is missing |
| `-v`, `--version` | Print the version |

Prompts go to stderr and only fill in what a flag, argument, environment
variable or stdin can also supply. They are shown only when stdin and stderr
are both terminals and nothing holds them back: `--json`, `--no-input`, a
non-empty `PACKDEX_NO_INPUT`, or a non-empty `CI` that is not `0` or `false`.
With prompts off, a command fails fast and names what is missing.

Commands that need a pack look for `packdex.toml` in the current folder and
above it. `--dir` picks another pack without changing folder:

```sh
packdex -C ~/packs/skyblock update --check
```

Other relative paths then start from that folder too, such as a jar for `add`
or the folder for `install --to`. Give an absolute path for a file elsewhere:

```sh
packdex -C ~/packs/skyblock add "$PWD/my-mod.jar"
```

## Packs in a workspace

In a [workspace](/packdex/commands/repo/), or any folder with packs in
`packs/<name>/`, you need not go into the folder of a pack:

```sh
packdex ls                          # the only pack, or packdex asks which one
packdex update --check --pack skyblock
```

- Inside a pack, that pack is used, unless `--pack` names another.
- Elsewhere the only pack in `packs/` is used, and packdex says which on stderr.
- With several packs packdex asks. When it cannot, it fails with exit code 2 and
  lists the names. Scripts should always give `--pack`, so that they still work
  once there is a second pack.

This works from every folder of the Git repository. Without Git, run packdex in
the folder that holds `packs/`. Packs in other places need `--dir`.

Unlike with `--dir`, other relative paths still start from the current folder:

```sh
packdex add ./my-mod.jar --pack skyblock
```

`search`, `info` and `launcher list` also work without a pack, so with several
packs they do not ask. Give `--pack` to search for what fits one of them.

## Exit codes

| Exit | Meaning |
|---|---|
| 0 | Success, including with warnings |
| 1 | Other failure |
| 2 | Wrong usage, or several packs and none was named |
| 3 | Invalid or stale manifest or lock |
| 4 | Could not resolve: no version, conflict, ambiguous |
| 5 | Network or platform failure |
| 6 | Integrity: hash or size mismatch, unsafe path |
| 7 | Blocked by policy: bundling, `--strict`, `update --check` found updates, EULA not accepted |
| 8 | `run server`: the server crashed or was not ready in time |
