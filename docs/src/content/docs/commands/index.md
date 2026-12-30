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

| Exit | Meaning |
|---|---|
| 0 | Success, including with warnings |
| 1 | Other failure |
| 2 | Wrong usage |
| 3 | Invalid or stale manifest or lock |
| 4 | Could not resolve: no version, conflict, ambiguous |
| 5 | Network or platform failure |
| 6 | Integrity: hash or size mismatch, unsafe path |
| 7 | Blocked by policy: bundling, `--strict`, `update --check` found updates, EULA not accepted |
| 8 | `run server`: the server crashed or was not ready in time |
