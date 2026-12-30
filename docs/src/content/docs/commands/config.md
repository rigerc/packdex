---
title: packdex config
description: Read and change your settings
---

```sh
packdex config list
packdex config get catalog
packdex config set concurrency 4
packdex config set curseforge_api_key
packdex config path
```

Credentials are saved in the system keyring, not in `config.toml`, and are never
printed. Leave out the value of a credential to type it at
a hidden prompt or pipe it in, which keeps it out of the shell history. On a
terminal the prompt is only shown when prompts are allowed (see
[commands](/packdex/commands/)); otherwise the command fails and names the
environment variable and the pipe. With prompts allowed, packdex also asks for a
key or another value that you leave out; an empty answer keeps the current value. `set <key> ""` removes a setting. See
[configuration](/packdex/configuration/).
