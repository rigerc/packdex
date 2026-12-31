# Packdex site publishing

The ready-made `scripts/build-site.sh` discovers all Packdex projects and invokes Packdex's built-in site feature.

## Generate locally

```bash
./scripts/build-site.sh website
```

The script exits successfully with a clear message if no projects exist. With one project it generates that project's site; with multiple projects it generates the comparison site.

For a one-off page:

```bash
packdex site packs/<pack-name> --open
```

## GitHub Pages

Run `packdex repo --pages` in the workspace to add `.github/workflows/site.yml`, which builds the site and deploys it to GitHub Pages. The workflow only runs for public repositories and installs the pinned packdex build through `.github/actions/setup-packdex`. Enable Pages with GitHub Actions as the publishing source in repository settings.

Review generated pages and links before publishing. Project names, metadata, mod listings, links, and the settings in config files (also server-only ones) may be public. Packdex does not look for passwords or tokens in them. Keep generated output dedicated to the site because Packdex may replace it when rebuilding.
