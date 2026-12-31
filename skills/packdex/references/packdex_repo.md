# packdex repo

Create a workspace for several packs

Create a workspace for several packs: a packs folder, scripts, docs, GitHub
Actions, Git hooks that rebuild the site, and AGENTS.md and the packdex skill
for coding agents. Existing files are kept. The hooks are turned on only in a
repository that packdex initializes. With prompts allowed, packdex asks for the pin when this build has no
version to pin, and whether to add the Pages workflow.

```
packdex repo [dir] [flags]
```

### Options

```
      --dry-run[=true|false]         show what would happen and write nothing
  -h, --help[=true|false]            help for repo
      --no-ci[=true|false]           write no GitHub Actions workflows
      --no-git[=true|false]          do not run git init
      --no-hooks[=true|false]        write no Git hooks that rebuild the site
      --no-skills[=true|false]       do not write the packdex skill for coding agents
      --pages[=true|false]           also add the GitHub Pages workflow; it publishes
      --pin string                   packdex tag or commit that CI installs (default: this packdex's version)
      --update-skills[=true|false]   bring an existing packdex skill up to date
```

### Options inherited from parent commands

```
      --catalog string          where to look projects up: auto, moddex or direct
  -C, --dir string              run as if started in this folder; a packdex.toml stands for its folder
      --json[=true|false]       print one JSON object on stdout
      --no-input[=true|false]   never prompt; fail when input is missing
  -y, --yes[=true|false]        skip optional prompts (never accepts the EULA)
```

