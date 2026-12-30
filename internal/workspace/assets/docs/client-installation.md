# Client installation

## Prism Launcher

From the pack directory, create an instance for the pack and link it the first time:

```bash
packdex launcher create prism <instance-name>
```

For an instance that already exists, link it instead:

```bash
packdex launcher link prism <instance-name>
```

`packdex play` installs the pack into the linked instance and starts it:

```bash
packdex play
```

Check the CLI help for the exact flags supported by your installed Packdex version:

```bash
packdex launcher --help
packdex play --help
```

## Official Minecraft Launcher

Treat the official launcher as a manual workflow unless the Packdex documentation explicitly adds native support.

1. Create or select an installation in the official launcher.
2. Configure its game directory to a dedicated directory for this pack.
3. From the Packdex project, install the pack into that directory:

   ```bash
   packdex install --to "/path/to/game-directory"
   ```

4. Ensure the launcher installation uses the correct Minecraft and NeoForge profile.
5. Launch and verify the pack.

Do not assume the game directory path is identical across operating systems or users. Back up existing game directories before installing over them.
