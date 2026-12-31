---
title: Default options
description: Give players starting settings and key bindings
---

Put an `options.txt` in `files/client/` to choose the settings and key bindings
players start with. It is Minecraft's own file, but needs only the lines you care
about:

```
version:3955
guiScale:3
key_key.jei.toggleOverlay:key.keyboard.unknown
```

Everything else gets the default of the game or mod. Keep the `version` line:
without it, Minecraft ignores a file that has key bindings.

## Take them from the game

Install the pack, change the settings in the game, close it, and copy the ones
you want:

```sh
packdex capture --option guiScale --option 'key_key.jei.*'
```

After that, `packdex capture options.txt` updates the values of the settings
that are in the pack's file and leaves the rest out. Private settings, such as the
last server and the sound device, are never copied.

Without `--option`, a pack that has no `options.txt` yet gets all settings. A short
list is better: graphics settings that suit your computer may not suit others.

## What players keep

When packdex installs or updates the pack:

| The player's `options.txt` | What happens |
|---|---|
| Is not there | Your file is written. Deleting it brings your defaults back |
| Lacks a setting of yours | It is added, and the old file goes to `.packdex/backup/` |
| Has the setting | The player's value stays, also when you change the default |

`--overwrite` replaces the whole file.

## Exported packs

Other launchers have their own rules. Some replace `options.txt` when a player
updates the pack. A mod that applies the defaults only when a player has none
prevents that:

| Loader | Add |
|---|---|
| NeoForge, Fabric | `packdex add default-options` |
| Fabric, Quilt | `packdex add yosbr` |

`packdex export` finds the mod and stores your `options.txt` where the mod looks
for it. You do not have to move the file. Without such a mod, the export warns.

If you already published a version with a plain `options.txt`, the first update
after adding the mod may still remove the player's file, since the launcher cleans
up what the old version brought.

## Resource packs

The `resourcePacks` setting names files, such as `file/My Pack 1.2.zip`. Update it
when you update the resource pack, or the game will not turn the new one on.
