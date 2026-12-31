---
title: packdex launcher
description: Find, link or create a launcher instance
---

```sh
packdex launcher list
packdex launcher list prism
packdex launcher link prism my-pack
packdex launcher create prism my-pack
```

`packdex play` uses an instance of a launcher that keeps the account, Java and
game process. Prism, Pandora and cmd-launcher are supported.
Pandora cannot run Quilt; use one of the others for a Quilt pack.

`launcher list [launcher]` lists the instances with their game folder, Minecraft
and loader versions. Without a name it uses the pack's linked launcher, else
`prism`. The linked instance is marked.

`launcher link <launcher> <instance>` links an existing instance to the pack in
`.packdex/local.toml`, which is not for Git. `launcher create <launcher>
<instance>` creates an instance with the pack's Minecraft and loader versions
and links it as managed. It never overwrites an existing folder. With prompts
allowed, missing names are asked for: link picks from the instances the launcher
has, create asks for a name. `play` updates
a managed instance's versions when the pack changes; an unmanaged instance must
match the pack.

`create` also writes the pack's memory and JVM flags for the client into the
instance. If no memory is set, it writes the
[estimate](/packdex/commands/memory/), once the pack has mods. `link` does not, and says when the instance differs from the pack. See
[packdex play](/packdex/commands/play/#memory-and-jvm-flags).

The configured command runs with an argument list, never through a shell, and
without packdex credentials. See [configuration](/packdex/configuration/).
