---
title: Publishing a page
description: Put the web page of a pack online
---

`packdex site` writes a web page that shows what your pack is about and lists its
mods. This guide puts it online.

## Make the page

```sh
packdex site --open
```

The page is in the folder `website` in your pack, and opens in your browser. Its
text comes from `packdex.toml`: give `summary` a good line, since it stands at the
top and in search results.

The page is public once it is online. It lists your mods and the names of the
files in `files/`, and shows the settings in your config files. packdex does not
look for passwords or tokens in them, so look through the **Config files** tab
before you publish. The page also shows settings from `packdex.toml`, such as the
authors and the recommended memory.

## Upload the folder

Any host for plain web pages will do. Upload everything in `website`, with
`index.html` at the top. Some hosts, such as Netlify and Cloudflare Pages, let you
drag the folder into your browser.

With a GitHub account you can also use GitHub Pages, without Git on your computer:

1. Create a new public repository on GitHub.
2. Choose **Add file**, then **Upload files**, and drag in everything from
   `website`. Commit.
3. Open **Settings**, then **Pages**. Under **Branch** choose `main` and
   `/ (root)`, and save.

After a minute or so, the same screen shows the address of your page.

When the pack changes, run `packdex site` again and upload the files again.

## Update it automatically

If the pack itself is in a GitHub repository, GitHub can build the page each time
you push. Open **Settings**, then **Pages**, and set **Source** to **GitHub
Actions**. Then add this file as `.github/workflows/website.yml`:

```yaml
name: Website

on:
  push:
    branches: [main]
  workflow_dispatch:

permissions:
  contents: read
  pages: write
  id-token: write

concurrency:
  group: pages

jobs:
  publish:
    runs-on: ubuntu-latest
    environment:
      name: github-pages
      url: ${{ steps.deployment.outputs.page_url }}
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version: '1.27.5'
          cache: false
      - run: go install github.com/rigerc/packdex/cmd/packdex@main
      - run: packdex site
      - uses: actions/upload-pages-artifact@v3
        with:
          path: website
      - id: deployment
        uses: actions/deploy-pages@v4
```

This workflow has not been tried in a real repository yet.

- It expects `packdex.toml` at the top of the repository. For a pack in a folder,
  use `packdex site my-pack --output website`.
- `packdex.lock` must be in the repository and up to date.
- It needs no keys or tokens of your own.
- Descriptions and icons change on Modrinth over time. Run the workflow by hand
  from the **Actions** tab to fetch them again.

## Several packs

One site can hold several packs and compare them:

```sh
packdex site one two --output my-website
```

Publish `my-website` in the same way. See [packdex site](/packdex/commands/site/).
