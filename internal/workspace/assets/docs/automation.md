# GitHub automation

Ready-made scripts are in `scripts/`. The workflows invoke the checked-in scripts rather than asking maintainers to recreate their logic.

## The packdex pin

Both workflows install packdex through `.github/actions/setup-packdex`, which builds a pinned ref from source:

```
go install github.com/rigerc/packdex/cmd/packdex@<ref>
```

`packdex repo` filled in the ref when it wrote the workspace, from `--pin` or from the version of the packdex that ran it. To pin another release or commit, run `packdex repo --pin <tag-or-commit>` again and commit the change. Do not use a moving `main` branch for reproducible CI.

When the workspace was written without a pin, the setup action fails with a message instead of installing something unpinned. The same happens in CI for a commit that was never pushed, or a ref that no longer exists.

Packs whose sources are only on CurseForge need a key to resolve: the validation workflow passes the `CURSEFORGE_API_KEY` repository secret through to packdex.

## Run locally

```bash
./scripts/validate-workspace.sh
./scripts/build-site.sh website
```

The validation script treats an empty workspace as valid. For populated workspaces it requires each project to have `packdex.toml` and `packdex.lock`, then runs Packdex installation with `--frozen` — so a stale lock fails instead of being refreshed — and a Modrinth export check.

## Publishing the site

`packdex repo --pages` adds `.github/workflows/site.yml`, also to an existing workspace. It builds the site and deploys it to GitHub Pages for public repositories. See [site publishing](site-publishing.md).

## Security

Never commit API tokens, `.env` files, or credentials. Use GitHub Actions secrets only for integrations you deliberately configure. Pin third-party Actions to reviewed versions or commit SHAs before production use.
