---
title: packdex capture
description: Copy game changes back into the pack
---

```sh
packdex capture
packdex capture config/jei
packdex capture options.txt
packdex capture --option 'key_key.jei.*'
```

Without a path, lists files that differ from `files/`; with prompts allowed,
packdex then asks which of them to copy. With paths, copies them
into the pack. `--side` is `client` (default) or `server`. The folder must have
been installed by packdex.

`options.txt` is special. If the pack has one, only the settings listed in it are
copied. If not, it gets every setting but private ones, such as the last server.
`--option` also copies the settings that match a name or pattern; repeat it for
more. See [default options](/packdex/guides/default-options/).
