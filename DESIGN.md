---
name: packdex
description: The desktop app's look, a dark pack library where each pack owns a mesh gradient
colors:
  ground: "#0e0f12"
  panel: "#17191e"
  surface: "#22252b"
  surface-hover: "#2b2f37"
  surface-pressed: "#353a44"
  border: "#31353e"
  text: "#e9ebee"
  text-muted: "#a9b0bb"
  action-green: "#2fd07a"
  on-action: "#04210f"
  danger: "#ff7b80"
  warning: "#ffc04d"
  success: "#52d68a"
  day-ground: "#eceef2"
  day-panel: "#ffffff"
  day-text: "#15181e"
  day-text-muted: "#515967"
  day-action-green: "#0f7a45"
typography:
  display: { fontSize: "1.85rem", fontWeight: 700, letterSpacing: "-0.5px" }
  title: { fontSize: "1.55rem", fontWeight: 700 }
  heading: { fontSize: "1.3rem", fontWeight: 600 }
  section: { fontSize: "1.15rem", fontWeight: 600 }
  body: { fontSize: "1rem", fontWeight: 400 }
  caption: { fontSize: "0.86rem", fontWeight: 400 }
rounded:
  control: "8px"
  panel: "12px"
spacing:
  gap: "8px"
  gutter: "16px"
components:
  button-primary: { backgroundColor: "{colors.action-green}", textColor: "{colors.on-action}", rounded: "{rounded.control}" }
  button: { backgroundColor: "{colors.surface}", textColor: "{colors.text}", rounded: "{rounded.control}" }
  pack-card: { backgroundColor: "{colors.panel}", textColor: "{colors.text}", rounded: "{rounded.panel}", height: "192px" }
---

# Design System: packdex

It covers the desktop app (`desktop/`), which is native MyGo. The code is the source: `desktop/internal/view/kit/theme.go` has the
colors and sizes, `mesh.go` the gradients, `status.go` the states.

## Overview

**Creative North Star: "The familiar library, lit by its packs"**

A dark pack library as people know it, finished to sit beside Raycast and Linear. Neutrals are quiet, so that color can
do two jobs: say which pack this is, and say what can be pressed. It is not a web dashboard, a hype launcher or a
Minecraft pastiche, and it does not trade density for size.

**Key Characteristics:**
- One mesh gradient per pack, always the same for the same name.
- Solid cards and panels over a dim mesh that fills the window.
- One green, for actions.
- Follows the desktop's light or dark, contrast, motion and text size. Dark is the one it is drawn for.

## Colors

Cool near-black neutrals, one green, and twelve mesh families.

- **Ground** is under everything and carries the dim mesh. **Panel** is behind cards, lists and dialogs. **Surface** is
  the face of controls, with a step for hover and one for pressed or chosen.
- **Action green** fills what acts, as Play and Add, checked boxes, progress and the focus ring.
- **Danger, warning, success** color text. Badges for work in progress, attention and errors have opaque grounds.
- The day theme has the same roles; its green and its state colors are darker, for white panels.

**The Green Acts Rule.** Green is for what acts, is checked or makes progress. A chosen item has a neutral ground.
On a mesh, Play is white, since green can be lost there.

**The Quiet State Rule.** A state that asks nothing of the user, as Ready, Done or Dependency, is plain muted text.

## Typography

The toolkit's own interface face (Inter in the builds seen) in one family. Sizes are parts of the theme's size, so they
grow with the user's text. Display is only for the name in the header of a pack. Counts use tabular figures;
versions do not. Only the game log is monospace.

## Layout

- A sidebar of 200 to 232px on the mesh, and the screen at its right.
- The library and the activity are on the mesh, with solid cards. An open pack is one panel, 8px from the window's edge.
- Cards are at least 272px wide and 192px high, 84px of it mesh; larger text makes them higher. Entries are one line; with large text in a small window, two.
- From 1040px the details of an entry are beside the list, below that under it. The smallest window is 860x560.

## Elevation & Depth

No shadows of its own. Depth is ground, panel, surface, and a 1px border around panels and cards.

## Shapes

Controls have 8px corners, cards and panels 12px. Meshes are cut by the corners of what holds them.

## Components

- **Mesh:** a deep base and three lights that fall off as a bell. Full strength on cards and tiles, 0.2 behind the window
  (0.18 by day), and darkened under the text of a header.
- **Backdrop:** takes the mesh of the open pack, and fades in 220ms. It jumps with reduced motion and is plain with high contrast.
- **Pack card:** mesh, name, versions, state, then Play and More. Chosen: a stronger neutral border, and a focus ring while
  the keys are on it.
- **Chosen row:** pressed surface, in lists and in the table. Set it, for the toolkit's own is the accent.
- **Dialog field:** `kit.Field`, whose help and error grow with the text of the user.
- **Notice:** `kit.ErrorBlock`, with its button inside the block.
- **Brand:** the cube of `assets/icon.svg` in its own colors, 20px with the name at the top of the sidebar, and 64px on the
  first screen of a new user. Nowhere else in the window.
- **Icons:** Lucide, 24px grid and 2px round lines, in the color of the text (`kit/icons.go`). Play and stop are filled, and
  the check of a small box is bolder. One picture has one meaning: the grid is the library, the open box an empty pack.
- **Buttons:** an icon goes before the words of what plays, stops, adds or updates. Others, as Cancel, Save and Dismiss, are
  words alone, and so are tabs, filters and menus. Only More and Close are an icon alone, with a label and a tooltip.
- **Sidebar item:** a 16px mesh or icon and a label. Chosen: pressed surface. With the keyboard: a focus ring as well.
- **Pack header:** name in Display, versions, state, white Play, and a dark translucent More.

## Do's and Don'ts

### Do:
- **Do** keep lists and paragraphs on solid panels; only the sidebar, titles and short lines are right on a mesh.
- **Do** run `TestTextOnMeshes` after changing a mesh: 4.5:1 for text, 3:1 for a long name in a header.
- **Do** add each new screen to `scenes()` in `layout_test.go`.

### Don't:
- **Don't** give a pack another color than its mesh.
- **Don't** use green to decorate or to mark a selection.
- **Don't** use pixel art, block textures or wallpaper.
