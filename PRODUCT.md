# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

The value above is the nearest one Impeccable offers. The main surface is a native desktop app: MyGo 1.0, Go only, with
no web view, HTML or CSS. Web guidance applies to it only where it is not about browser technology.

## Users

**Primary: pack authors.** People who build, update, test and publish Minecraft modpacks, often several side by side.
Where the needs of authors and players conflict, authors win. Authors play too, to test and enjoy their own packs.

## Product Purpose

packdex builds and maintains NeoForge, Fabric and Quilt modpacks and exports them for Modrinth and CurseForge. It covers
the life of a pack: start or import it, add and update mods, install, play or test it, and export it.

## Positioning

- A pack is a folder of plain files kept in Git: `packdex.toml` says what the author wants, `packdex.lock` records the
  exact files with their hashes, and `files/` is copied as it is.
- One pack targets both Modrinth and CurseForge. packdex pairs a mod's files on the two platforms, with ModDex to link
  their pages, and says which pairs are unproven.
- The command line and the desktop app work on the same folders, and either can be used without the other.

## Operating Context

Surfaces, in order of priority:

1. **Desktop app** (`desktop/`): the main surface for design work. It shows several packs side by side, changes them and
   plays them.
2. **Generated pack pages** (`internal/site/`): static pages `packdex site` writes, which authors publish for their pack.
3. **Docs site** (`docs/`): Astro and Starlight.

The command line (`cmd/packdex`) has the same engine and the widest set of features. Authors also edit pack files by hand, in
Git and with coding agents, while the app is open.

## Capabilities and Constraints

- One loader per pack: NeoForge, Fabric or Quilt. Minecraft 1.20.1 or later. No Forge.
- Packs install and play through Prism, Pandora or cmd-launcher. packdex can also start the game itself: NeoForge on
  Linux x86-64 so far, as an offline player. There is no sign-in, and the user still needs to own Minecraft.
- A CurseForge API key is optional. Credentials live in the system keyring and never in a pack, log or error.
- The desktop app puts Linux first. Other systems are built but not tested.
- The app can add, remove, update, pin, pair and edit. Working on several packs at once, and screens for new pack,
  import, export, configs, checks and a test server, are planned (`spec/PLAN-desktop.md`, steps 9 and 10).
- Terms: pack, workspace, entry, key, lock, side (client, server, both), pin, pair, loader. `spec/SPEC.md` is the
  authority for behaviour and file formats.

Current behaviour, not confirmed as a lasting commitment:

- Changes to a pack show their effect before they are applied.

## Brand Commitments

The user chose the category's familiar look for the desktop app (a dark pack library with a card grid), with mesh gradient
backgrounds, to sit beside Raycast and Linear in finish. It must not look like a web dashboard, a hype-driven game launcher
or a Minecraft pastiche, and must not show less at once.

The name is packdex; whether it is fixed is undecided. The logo is the cube in `assets/icon.svg`, for the app and the
documentation alike. `just icon` makes the copies of it after a change.

packdex is independent: never suggest that ModDex, Modrinth, CurseForge, NeoForged, FabricMC or QuiltMC makes or endorses
it. Ratings shown are reviews from ModDex and are credited to it.

## Evidence on Hand

- Fake packs and named app states for realistic content: `desktop/internal/fixture/`, run with `scripts/ui-harness.sh`.
- Example pack files: `spec/examples/`.
- Logo: `assets/icon.svg`. Documentation: `README.md`, `docs/src/content/docs/`.

There are no testimonials, user counts, press or case studies on record; do not invent any. How often size pairing is
right has not been measured, and exports have not been checked by launching them in Prism, the Modrinth App or the
CurseForge App. Do not claim either.

## Product Principles

1. **The files are the truth.** The app keeps no database of packs. Edits by hand, by Git, by an agent or by the command
   line show up on their own.
2. **Authors first.** Building and maintaining packs leads; playing serves it.
3. **The desktop app leads design work.** Pack pages and docs each follow their own job.

## Accessibility & Inclusion

No standard is confirmed. The app's layout tests currently cover named and reachable controls, light and dark, 100% and
150% text, and windows down to 860x560.
