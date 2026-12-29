# packdex documentation

The documentation site (Starlight on Astro). The pages in
`src/content/docs/` are written by hand: no page is generated from the code,
so update them whenever a command, flag or setting changes.

- `sidebar.mjs` lists the pages; it has one entry per command page.
- `config.mjs` sets the title, GitHub link and, for production, the URL and
  base path (`https://rigerc.github.io/packdex`).
- `.github/workflows/docs.yml` builds and deploys the site to GitHub Pages on
  every push to `main`.

## Commands

Run from `docs/`, with [Bun](https://bun.sh/):

| Command | Action |
|---|---|
| `bun install` | Install dependencies |
| `bun run dev` | Start a dev server on `localhost:4321` |
| `NODE_ENV=production bun run build` | Build the production site into `dist/` |
| `bun run preview` | Preview the built site |

From the repository root, `just docs-dev`, `just docs-build`, `just
docs-preview` and `just docs-clean` wrap the same commands.
