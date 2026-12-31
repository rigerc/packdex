# Server deployment

Deploy each pack to its own server directory. Do not share generated server files between unrelated packs.

## Install

From the pack directory:

```bash
packdex install --side server --to "/path/to/server-directory"
```

Review the current Packdex server guide for runtime prerequisites and supported options. Server setup may require a compatible Java runtime and separate NeoForge provisioning.

## Validate and run

Use the commands supported by your installed Packdex version:

```bash
packdex run server --check
packdex run server
```

Only use an EULA acceptance flag after the operator has reviewed and agreed to the Minecraft EULA.

## Update a live server

1. Stop the server cleanly.
2. Back up the world, configuration, and any server-specific files.
3. Update the Packdex project and review `packdex.toml` / `packdex.lock` changes.
4. Install the updated server files.
5. Review configuration changes and restore any required server-specific settings.
6. Start the server and verify logs and gameplay.

Never run an update against a live server directory without a backup and a maintenance window.
