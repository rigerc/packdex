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
| `-y`, `--yes` | Do not prompt; keep the defaults |
| `-v`, `--version` | Print the version |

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
