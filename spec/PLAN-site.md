# Web pages for packs: plan

Status: agreed on 2026-12-30. Nothing built yet. Once built, [SPEC.md](SPEC.md) wins where it differs.

`packdex site` writes a static web page for a pack: what it is about, its mods, what they need and its
config files. With several packs it also writes a front page that compares them. It is based on
`packsite` (the `modpacksitemaker` repository, commit `fc4a0cb`), and keeps its design, page script and
rules, but not its pages for quests.

```
packdex site                            # this pack, to dist/site/index.html
packdex site packs/a packs/b            # a front page, and dist/site/<slug>/index.html for each
packdex site --output public
```

## 1. Decisions

D1. **Port to Go, inside packdex.** The binary stays the only thing to install. Calling `packsite`
would need Python, and its Astro successor needs Node. The port starts from the Python version: it
renders plain HTML, as Go will. `site.css`, `site.js` and the font are taken over and embedded.

D2. **Only packdex packs.** Input is a folder with `packdex.toml` and a current `packdex.lock`. A stale
lock is `lock_stale`, as in `export`. The readers for Modrinth links, `.mrpack` and Pakku are not
ported: `packdex import` covers NeoForge packs, and Fabric packs stay with `packsite`.

D3. **A new command, not an `export` target.** It takes several packs, writes a folder and has none of
the bundling rules.

D4. **Words go in an optional `site.toml`** beside `packdex.toml`, in Git, with its own schema. A
`[site]` table in the manifest would need manifest format 3 and would mix page text with resolution.
Without the file, the page uses `summary` from the manifest.

```toml
format = 1
tagline = "One line about the pack."
description = """Longer text.

An empty line starts a new paragraph."""

[[links]]
label = "Download"
url = "https://example.com"

[[configs]]
name = "Rules"
description = "What this file changes."
tags = ["Server"]
file = "config/rules.toml"
```

   Lengths and checks are those of `packsite`. `file` is a path in the game folder and must exist in
   `files/`. `listed` is dropped: a pack that should not be on the site is simply not named.

D5. **One output folder holds one site.** Each build replaces what an earlier build wrote there,
including pages of packs that are no longer named. It only touches pages with
`<meta name="generator" content="packdex">` and the two font files beside them; other files, such as
`CNAME`, stay. An `index.html` without that mark is an error. The default `dist/site` goes through
`install.RefuseLinks`. This replaces `packsite`'s `--prune`.

D6. **No credentials.** The command does not open the keyring, and asks Modrinth without a token even if
`MODRINTH_TOKEN` is set. Otherwise the description of a private project could end up on a public page.

D7. **No answer from Modrinth is an error** (exit 5) when the pack has Modrinth projects. The page would
silently lose its themes, icons and descriptions. Missing details of single projects are not an error.

D8. **No quests.** `packsite` shows those of Ember's Questing. That is a large part of the work for one
mod, so the reader, the tab and the parts of the script for them are not ported.

## 2. Where the data comes from

The lock answers most of what `packsite` has to look up, so every entry has a name and a version.

| On the page | From |
|---|---|
| Name, version, Minecraft, loader | `packdex.toml` |
| Project name, version, type | Lock; the current Modrinth title wins if there is one |
| Side | `Entry.EffectiveSide` |
| "Optional" mark (new) | `optional` in the manifest |
| Description, icon, categories, download count | Modrinth, `Projects` in bulk |
| The same for projects only on CurseForge | `Catalog.Info`: ModDex, without categories. It is asked one by one, and not again after an outage, as in `withLicenses` |
| Links | Modrinth `PageURL`; `curseforge.com/projects/<id>`, as in `bundled.md`; the GitHub repository. None for `url` and `local` |
| Which mods need which | `dependencies` in the lock, plus `requirements` matched to `mods` and `nested_mods` of other entries |
| Config files | Paths below `files/`, once each over `common`, `client` and `server` |
| Files without a name | Jars and zips in the entry folders below `files/`: counted, never named |

Needed changes: `IconURL` and `Categories` on `platform.Project`, filled by `modrinth`; `IconURL` on
`catalog.Info`, filled from ModDex's `logo_url`. `fullstructcomp` makes every full literal of these
types change too.

## 3. Rules kept from packsite

- The page never shows jar names, hashes, internal IDs, download counts or the contents of config
  files. Paths of config files are shown, except those in
  `config/embersquesting/`, which name hidden quest chapters.
- No requests to an API from the page, and no timestamps. The same pack and the same metadata give the
  same bytes. Icons load from Modrinth's and CurseForge's image hosts.
- The whole list is readable without JavaScript.
- No label means "needed on both sides", and the page says so.
- Projects of two packs are matched by platform ID, then file hash, then mod ID, never by name. A
  difference that is not certain is shown as such.
- The colours keep a contrast of 4.5:1, which a test checks.

## 4. Packages

| Package | Content | From |
|---|---|---|
| `internal/site` | `site.toml`, page model, needs, themes, matching, rendering, writing. Embeds templates, CSS, script and font. No network | `site*.py`, `templates/` |
| `internal/app/site.go` | `Deps.Site`: opens packs, checks locks, fetches metadata, calls `site` | `cli.py`, `site_meta.py` |
| `internal/cli/site.go` | Flags, text and JSON output | `cli.py` |

- Use `html/template`: names and descriptions come from strangers. Only embedded CSS and script skip the
  escaping. Line colours are classes, but the rings of the stops are gradients in
  `style`, which it would replace with `ZgotmplZ`. Build those as `template.CSS` from the fixed colour
  names only.
- Export a function from `internal/install` for the files of a pack, so that `site` keeps its rules
  on layers, symlinks and ignored files.
- `internal/site` goes in `COVERED_PACKAGES`.

## 5. Steps

Each step ends with `make check` and can be merged alone.

| # | Step | Size | Done when |
|---|---|---|---|
| 1 | Metadata fields on `platform.Project` and `catalog.Info` | S | Recorded answers give icon and categories |
| 2 | `site.toml`: parser, schema, example, SPEC section | S | Go validator and schema agree on valid and invalid files |
| 3 | Page model: projects, needs, themes, config files | M | Tests ported from `test_site.py` pass |
| 4 | Page of one pack: templates, script, writer, `packdex site`, docs, skill | L | See the check below |
| 5 | Front page and comparison of several packs | M | Tests ported from `test_site_match.py` pass; two versions of one pack show only real differences |
| 6 | Guide "Publishing a page", with an example workflow for GitHub Pages | S | Example works in a test repository |

**Check for step 4.** Build one NeoForge `.mrpack` with `packsite`, and import it and build it with
packdex. Projects, sides, themes, stops and config files must be equal, apart from what section 2
explains: more mods with needs, and names for all entries. Then try search, filters, tabs, both views,
compact rows and both themes in a browser, on wide and phone widths and without JavaScript.

Notes:

- **Step 4:** tests also cover a name with `</script>`, an `index.html` that is not ours, a linked
  `dist`, a second build with identical bytes, and a pack folder that is unchanged apart from `dist/`.
  A release needs the font's licence: `cabin-OFL.txt` is written beside each page.
- **Step 5:** a slug comes from the pack's name, as for exports. If two packs have the same one, the
  first named keeps it and the next gets its version behind it; if that is taken too, it is an error.
  Every packdex entry has a name, so `packsite`'s handling of unnamed files across packs is dropped.

Command output: `data` has `output` and `pages`, each with `name`, `path` and the number of projects.
No new exit code. SPEC gets a section for pages and a row for `site.toml`; also update `README.md`,
`docs/` (`commands/site.md`, sidebar), `AGENTS.md` and `scripts/skill.sh`.

## 6. Risks

- **Two copies of the design.** `packsite` and packdex will drift apart. Decide after step 5 whether
  `packsite` stays for Fabric packs or stops.
- **`packsite` is private and packdex is public.** The port publishes its code and design. Do not
  take over its pack records, word lists or names of private packs, also not in tests.
- **CurseForge-only projects** have no categories, so they are on no theme line. A pack made mostly of
  them gets a page with a plain list. Mapping CurseForge's categories can come later.
- **ModDex terms** are unread (IMPLEMENTATION 5.5). Showing its descriptions on public pages is a new use.

## 7. Open

- Is a GitHub link right for every `github` entry? The repository could be private. Decide before step 4.
