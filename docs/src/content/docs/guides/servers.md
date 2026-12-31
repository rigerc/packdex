---
title: Running a server
description: Install and update a server from a pack
---

packdex installs mods and files into a server folder and can install the loader
and start a local test server.

## From a pack folder

```sh
packdex install --side server                    # into run/server
packdex install --side server --to /srv/mc       # remembered for next time
```

## From Git, on the server itself

```sh
cd /srv/mc
packdex install https://github.com/you/my-pack --side server --ref v1.2.0
packdex install                                  # later: update from the same place
```

This needs `git`. The repository is checked out under `.packdex/source` in the
server folder. A private repository works with whatever access your Git already
has; credentials in a URL are used but not stored. A Git, folder or archive
source is installed exactly as locked.

## From one file, without Git

Make the file with `packdex export packdex` and copy it to the server:

```sh
cd /srv/mc
packdex install /srv/packs/my-pack.zip --side server
packdex install                                  # later: after replacing the file
```

To update, put the new archive in the same place, or name another one. The mods
are downloaded, and some from CurseForge need a
[key](/packdex/configuration/) on the server. The export lists which.

Stop the server before updating it. Use `--dry-run` to see what would change.

## Your edits are kept

packdex records what it installed in `.packdex/state.json` and never deletes a
file it did not install.

| Situation | What happens |
|---|---|
| You edited a file from `files/` and the pack changed it | Yours stays, the new one is written as `<name>.new` |
| You edited a mod file and the pack changed it | Yours is moved to `.packdex/backup/`, the new one is written |
| The pack dropped a file you did not edit | It is deleted |
| The pack dropped a file you edited | It stays |

In an instance, `options.txt` has [its own rules](/packdex/guides/default-options/).

`--overwrite` replaces your edits from `files/` instead. All downloads are
verified before anything changes, and an interrupted install is finished or
undone by the next run.

To bring changes made in the game folder back into the pack, use
`packdex capture`.

## Test a server locally

```sh
packdex run server                # install the loader and run in run/server
packdex run server --check        # CI: fresh run/check folder, stop when ready
packdex run server --accept-eula  # answer the EULA for this run
```

`run server` picks Java 17 or 21 to match the Minecraft version, checks the
EULA (never through `--yes`), and waits for the server's `Done` line. Crashes
and timeouts exit 8 with the crash report's reasons. Set `java_paths` in
`config.toml` if Java is not in the usual places.

The server gets as much memory as packdex [estimates](/packdex/commands/memory/)
for its mods. Give it more with `packdex java set --server --memory 8G`, or add
`--local` to change it only on this computer. See
[Memory and JVM flags](/packdex/commands/run/#memory-and-jvm-flags).
