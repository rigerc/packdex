---
name: go-desktop-design
description: Design guidance for Go desktop apps built with MyGo native UI. Covers window layout, hierarchy, spacing, type, color, actions, empty/loading/error states, interface wording, keyboard use and accessibility. Use this whenever creating, restyling or reviewing any screen, window, dialog, settings page or widget arrangement in a Go desktop app, even if the request is only "add a page for X", "this looks off" or "polish the UI" and never mentions design.
---

# Go desktop design

The aim is an app that feels native and calm: the user's content is what stands out, and the controls are where a desktop user expects them.

This skill decides how a screen should look and behave. For which MyGo widget does a job, motion, or custom drawing, use the MyGo skills if the project has them, and confirm APIs against the version in `go.mod`.

## Before writing a view

State three things, briefly:

1. Who is using this screen and the one task it serves.
2. What they should notice first.
3. The window pattern, with a rough ASCII wireframe for any new screen.

| Pattern | Use for | Shape |
|---|---|---|
| Single task | one job: convert, export, sign in | content column, action at its end |
| Library | several collections of things | sidebar, then list or table |
| List and detail | browsing and inspecting | resizable split |
| Document | editing one thing per window | toolbar, then the content edge to edge |
| Settings | preferences | form in its own window or dialog |

Existing screens in the project set the precedent. Change the pattern only when asked to redesign.

## Principles

- **One primary action per view.** `ui.PrimaryButton` marks it; everything else is a plain button, a menu item or a context menu. Two accent buttons mean the choice has not been made.
- **One header per screen.** Name a thing once. Don't repeat the sidebar selection in a page title and again in a panel heading.
- **Space before lines, lines before boxes.** Group with spacing first, a divider second, a bordered card only for a self-contained object. Never nest cards.
- **Nothing jumps.** Keep room for actions that appear on selection, keep old content visible while refreshing, and keep rows keyed so controls stay put under the pointer.
- **The system decides the basics.** System font, system accent, light and dark. A brand accent is one `Theme.WithAccent`, not colors scattered through views.
- **Undo beats confirm.** Act at once and offer Undo when it can be reversed. Ask only before what cannot be.

## Tokens

- **Spacing**, on a 4-point grid: 4 between a label and its value, 8 between related controls, 16 between groups and as pane padding, 24 between sections. Inner spacing stays smaller than outer.
- **Type**, relative to the theme size so the user's text setting applies: title 1.5, section 1.15, body 1, caption 0.9. Semibold for headings; no all caps.
- **Color**, from `s.Palette` only. `Text` for content, `TextMuted` for supporting text, `Accent` for the primary action and selection. `Danger`, `Warning`, `Success` carry meaning only, always with a word or icon beside them.
- **Shape**: leave control radius and height to the theme. Match any card to it.

## Actions

- Label with verb and object: "Export report", not "OK" or "Submit". Keep the same word in the button, dialog and toast.
- Add "…" only when the command needs more input before it acts.
- In dialogs, Cancel then the action, aligned to the end. Use `ui.AlertDialog` for risk, and mark the dangerous button `Destructive`.
- Icon-only buttons need a `Label` and a `Tooltip`. Prefer text when the icon is not universal.
- Everything in a context menu is also reachable another visible way.

## States

Design each of these for every screen that loads or lists something:

| State | Show |
|---|---|
| First use | what goes here and the button that adds it |
| No results | what was searched and a way to clear it |
| Loading | a placeholder where content will land; a spinner only for unknown length |
| Long task | progress with real numbers, and Cancel |
| Error | what failed, what to do, and Retry, next to where it happened |
| Success | the changed content itself; a toast only if the change is out of sight |

Toasts are for outcomes the user can miss safely. An error that needs action stays on screen.

## Wording

Sentence case, plain verbs, the user's terms rather than the code's. Errors say what happened and how to fix it, without apology. Don't show raw `err.Error()` when it names internals: write a message and keep the detail available. Don't write instructions for what a well-labeled control already says.

## Desktop behavior

- Every task works from the keyboard. Put commands in the menu bar with their standard accelerators, and keep the Edit menu.
- Return runs the default action, Escape dismisses, and focus starts on the first field of a dialog.
- Set `StateKey`, and a minimum size at which the main task still works. Check the layout there: the primary action must never be clipped.
- Extra width goes to content, not to stretched buttons and inputs. Cap form and prose width.
- Use tables for comparing fields across items, lists for scanning one thing. Right-align numbers.

## Review before reporting done

- Can you point to the one thing seen first and the one primary action?
- Are empty, loading and error states built, not just the full one?
- Light and dark, minimum size, large text, keyboard only?
- Any literal color, unlabeled control or repeated heading?

Test behavior with `ui.NewTester` (`SetDark`, `Resize`, `SetPreferences`) and run `go tool mygo vet .`. A tester does not show how a screen looks: capture it or run the app, and if you could not, say the look is unchecked.

Code for the common patterns is in `references/patterns.md`.
