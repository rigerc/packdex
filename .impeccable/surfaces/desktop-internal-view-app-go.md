---
version: 1
slug: "desktop-internal-view-app-go"
primary_target: "desktop/internal/view/app.go"
related_targets: []
---

## Scope
Desktop app (desktop/internal/view): library, pack, activity, game and dialogs. Look and layout may change; every feature, command and wording stays.

## Mode
operate

## Audience and job
Pack authors with several packs. First job on opening: play a pack. Then maintain it.

## Constraints
Native MyGo, no web view. Must not read as a web dashboard, hype launcher or Minecraft pastiche, and must not show less at once than before. Follows the desktop's light or dark, contrast, motion and text size. 860x560 and 150% text keep working.

## Direction contract
- THESIS: The familiar dark pack library, finished to Raycast and Linear precision, where each pack owns one mesh gradient. It refuses pixel art and wallpaper hype.
- OWN-WORLD: Near-black cool neutrals, one solid inset panel, green only on actions, a four-colour mesh per pack made from its name; Inter in tight weights, tabular numbers.
- STORY: The author knows a pack by its gradient, sees its state, plays it or opens it; the window takes the light of the open pack.
- FIRST VIEWPORT: Sidebar on the dim mesh with every pack; title, search, view switch and Add folder, over a three-column grid of solid cards: mesh, name, versions, state, green Play. An open pack is one solid inset panel under a mesh header.
- FORM: The category standard, picked by the user ("The usual", with "Mesh gradient backgrounds"), beside Raycast and Linear. seed:f072bcdfc55c5326
- FINISH: "unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance"

Signature interaction: opening a pack cross-fades the window backdrop to its gradient. Motion grammar: 220 ms ease-out, state changes only, none with reduced motion.
