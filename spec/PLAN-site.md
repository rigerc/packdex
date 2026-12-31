# Web pages for packs: plan

Status: agreed on 2026-12-30. All steps are done; the example workflow of step 5 is untested. Once built, [SPEC.md](SPEC.md) wins where it differs.

`packdex site` writes a static web page for a pack: what it is about, its mods, what they need and its
config files. With several packs it also writes a front page that compares them. It is based on
`packsite` (the `modpacksitemaker` repository, commit `fc4a0cb`), and keeps its design, page script and
rules, but not its pages for quests.

```
packdex site                            # this pack, to website/index.html in it
packdex site --open                     # and shows it in the browser
packdex site a b --output my-website    # a front page, and my-website/<slug>/index.html for each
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

D4. **No file for page text.** The page says only what `packdex.toml`, the lock and the platforms say. The
manifest's `summary` is the tagline. `packsite`'s `site.json`, with its longer description, links, config
highlights and `listed`, is not ported. A pack that should not be on the site is simply not named.

D5. **One output folder holds one site.** Each build replaces what an earlier build wrote there,
including pages of packs that are no longer named. It only touches pages with
`<meta name="generator" content="packdex">` and the two font files beside them, and removes only those that link
up to a front page; other files, such as
`CNAME`, stay. An `index.html` without that mark is an error. The default is `website/` in the pack, which pack makers can find and
upload. A site with several packs belongs to none of them, so it needs `--output`. The default goes through
`install.RefuseLinks`. This replaces `packsite`'s `--prune`.

D6. **No credentials.** The command does not open the keyring, and asks Modrinth without a token even if
`MODRINTH_TOKEN` is set. Otherwise the description of a private project could end up on a public page.

D7. **No answer from Modrinth is an error** (exit 5) when the pack has Modrinth projects. The page would
silently lose its themes, icons and descriptions. Missing details of single projects are not an error.

D8. **No quests.** `packsite` shows those of Ember's Questing. That is a large part of the work for one
mod, so the reader, the tab and the parts of the script for them are not ported.

## 2. Where the data comes from

The lock answers most of what `packsite` has to look up. Only `url` and `local` entries have no real name:
the lock names them after their file.

| On the page | From |
|---|---|
| Name, version, summary, Minecraft, loader | `packdex.toml` |
| Project name, version, type | Lock; the current title on the platform wins. A `url` or `local` entry gets the name in its jar, else its mod ID in plain words, else "Unnamed mod" |
| Side | `Entry.EffectiveSide`; where that is `both`, the detected side, since many packs mark every mod for both |
| "Optional" mark (new) | `optional` in the manifest |
| Description, icon, categories, download count | Modrinth, `Projects` in bulk |
| The same for projects only on CurseForge | `Catalog.Info`: ModDex, without categories. It is asked one by one, and not again after an outage, as in `withLicenses` |
| Links | Modrinth `PageURL`; `curseforge.com/projects/<id>`, as in `bundled.md`; the GitHub repository, also if it is private. None for `url` and `local` |
| Which mods need which | `dependencies` in the lock, plus `requirements` matched to `mods` and `nested_mods` of other entries. If several entries would do, none is named |
| Config files | Paths below `files/`, once each over `common`, `client` and `server` |
| Files without a name | Jars and zips in the entry folders below `files/`: counted, never named. An unpacked pack there counts once |

`platform.Project` has `IconURL` and `Categories` for this, and `catalog.Info` has `IconURL`. Search
results have no categories, since Modrinth mixes the loaders into them.

## 3. Rules kept from packsite

- The page never shows jar names, hashes, internal IDs or download counts. (Since then it shows the settings in
  config files; see SPEC 6.6.) Paths of config files are shown, except those in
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
| `internal/site` | Page model, needs, themes, matching, rendering, writing. Embeds templates, CSS, script and font. No network | `site*.py`, `templates/` |
| `internal/app/site.go` | `Deps.Site`: opens packs, checks locks, fetches metadata, calls `site` | `cli.py`, `site_meta.py` |
| `internal/cli/site.go` | Flags, text and JSON output | `cli.py` |

- Use `html/template`: names and descriptions come from strangers. Only embedded CSS and script skip the
  escaping. Line colours are classes, but the rings of the stops are gradients in
  `style`, which it would replace with `ZgotmplZ`. Build those as `template.CSS` from the fixed colour
  names only.
- `install.PackFiles` lists the files of a pack, so that the page follows the rules for layers, symlinks
  and ignored files.
- `internal/site` goes in `COVERED_PACKAGES`.

## 5. Steps

Step 3 was checked on 2026-12-30 with two public packs of 158 and 80 mods: names, sides, categories,
descriptions, icons, links, needs, themes and config files are the same as `packsite` gives. Step 4 was checked with the same two: all 217 rows of
the front page have the same packs and the same verdict on their versions.

Each step ends with `make check` and can be merged alone.

| # | Step | Size | Done when |
|---|---|---|---|
| 1 | Metadata fields on `platform.Project` and `catalog.Info` | S | Recorded answers give icon and categories |
| 2 | Page model: projects, needs, themes, config files | M | Tests ported from `test_site.py` pass |
| 3 | Page of one pack: templates, script, writer, `packdex site`, docs, skill | L | See the check below |
| 4 | Front page and comparison of several packs | M | Tests ported from `test_site_match.py` pass; two versions of one pack show only real differences |
| 5 | Guide "Publishing a page", with an example workflow for GitHub Pages | S | Written; the workflow was not tried in a repository |

**Check for step 3.** Build one NeoForge `.mrpack` with `packsite`, and import it and build it with
packdex. Projects, sides, themes, stops and config files must be equal, apart from what section 2
explains: more mods with needs, and other names for files that are on no platform. Then try search, filters, tabs, both views,
compact rows and both themes in a browser, on wide and phone widths and without JavaScript.

Notes:

- **Step 3:** tests also cover a name with `</script>`, an `index.html` that is not ours, a linked
  `website`, a second build with identical bytes, and a pack folder that is unchanged apart from `website/`.
  A release needs the font's licence: `cabin-OFL.txt` is written beside each page.
- **Step 4:** a slug comes from the pack's name, as for exports. If two packs have the same one, the
  first named keeps it and the next gets its version behind it; if that is taken too, it is an error.
  Every entry has some name on the page, so `packsite`'s handling of unnamed files across packs is dropped.

Command output: `data` has `output` and `pages`, each with `name`, `path` and the number of projects.
No new exit code. SPEC gets a section for pages; also update `README.md`,
`docs/` (`commands/site.md`, sidebar), `AGENTS.md` and `scripts/skill.sh`.

## 6. Risks

- **Two copies of the design.** `packsite` and packdex will drift apart. Decide after step 4 whether
  `packsite` stays for Fabric packs or stops.
- **`packsite` is private and packdex is public.** The port publishes its code and design. Do not
  take over its pack records, word lists or names of private packs, also not in tests.
- **CurseForge-only projects** have no categories, so they are on no theme line. A pack made mostly of
  them gets a page with a plain list. Mapping CurseForge's categories can come later.
- **ModDex terms** are unread (IMPLEMENTATION 5.5). Showing its descriptions on public pages is a new use.
