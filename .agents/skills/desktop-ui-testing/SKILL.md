---
name: desktop-ui-testing
description: Run, look at and test the packdex desktop app without a display, on fake packs. Use when changing or reviewing anything in desktop/internal/view, reproducing a bug of the desktop app, checking a screen or dialog at other sizes, in the dark or with large text, or writing a test of the view.
---

# Testing the packdex desktop app

`scripts/ui-harness.sh` runs the real view on a fake engine: no display, no
network, and none of the user's packs. What you add, update or remove stays so
until the harness stops. Run it from the repository root.

## Loop

1. **Reproduce** in the harness what you were told, before reading much code.
2. **Write a Go test** that fails for that reason (see below), and see it fail.
3. **Fix** it, and see the test pass.
4. **Look** in the harness again. Take a screenshot when the change can be seen.
5. **Stop** the harness.

## Driving it

```sh
scripts/ui-harness.sh states                          # the states to open
scripts/ui-harness.sh start -fixture pack -size 860x560
scripts/ui-harness.sh do snapshot -i                  # controls, with refs as @e12
scripts/ui-harness.sh do click @e12 --settle          # act, and read what changed
scripts/ui-harness.sh do wait --text "1 removed"
scripts/ui-harness.sh do screenshot /tmp/pack.png     # then read the file
scripts/ui-harness.sh stop
```

`start` takes `-dark`, `-text 1.5`, `-button 0` (the answer to the next message
dialog, as Accept of the EULA) and `-folder /path` (the answer to the next folder
dialog); repeat the last two for more dialogs. It rebuilds the app and replaces
the harness of this worktree, so run it again after each change of the code.
`do` passes any command on to `mygo-automation`; its skill has them all.

- **`click` proves that a user can get there; `press` does not.** `press` works on
  a button that is off the window. `offscreen` in a snapshot says so too.
- **Wait for text, never sleep.** `--settle` waits for the drawing, not for a task
  or a search: use `wait --text`, or `wait --gone --text`.
- A list only has the rows that show. Scroll or search to get at the others.
- Menus that open with a right click cannot be driven.

## Tests to keep

They are in `desktop/internal/view`. Use plain Go tests, and a state of
`desktop/internal/fixture` or packs of your own:

```go
func TestRemoveTakesTheEntryOut(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "pack", open: nil}, 1) // or libraryOf(t, myPack(...))
	w.click("Sodium")
	w.wait("All details")
	w.choose("More for this entry", "Remove…")
	w.wait("Remove sodium?")
	w.click("Remove")
	w.wait("1 removed")
	if calls := w.app.Engine.CallsOf("Remove"); len(calls) != 1 {
		t.Errorf("calls = %q", calls)
	}
}
```

`Engine.CallsOf` has what the view asked for, and each `…Fn` of the fake engine
can be replaced. A state that is missing goes in `internal/fixture`, where the
harness gets it too.

`TestLayoutSweep` opens every scene at three sizes, light and dark, at 100% and
150% text. It fails for a control without a name, one that cannot be reached, and
a list that runs out of the window. Add each new screen and dialog to `scenes()`.
Fix what it finds. `knownLayoutProblems` is for what cannot be fixed in the same
change, with the reason.

It does not see cut-off or overlapping text, colors or spacing. Look at
screenshots for those, at 860x560 and with `-dark` and `-text 1.5`.

Run `cd desktop && go test ./internal/view`, and `make check-desktop` when done.
