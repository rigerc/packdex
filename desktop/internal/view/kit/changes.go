package kit

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
)

// ChangeLine says one change of a lock in a line: what happened to which entry,
// and for a dependency what needs it.
func ChangeLine(c app.Change) string {
	name := c.Name
	if name == "" {
		name = c.Key
	}
	var line string
	switch c.Action {
	case app.ActionAdded:
		line = "+ " + name + " " + c.To
	case app.ActionRemoved:
		line = "− " + name + " " + c.From
	case app.ActionPaired:
		line = "⇄ " + name + ", paired with the other platform again"
	default:
		line = "↑ " + name + " " + c.From + " → " + c.To
	}
	line = strings.TrimRight(line, " ")
	if c.Dependency {
		line += " (dependency"
		if len(c.NeededBy) > 0 {
			line += " of " + strings.Join(c.NeededBy, ", ")
		}
		line += ")"
	}
	return line
}

// ChangeColor is the color of a change: green for what comes in, red for what
// goes.
func ChangeColor(c app.Change) s.Color {
	switch c.Action {
	case app.ActionAdded:
		return s.Palette.Success
	case app.ActionRemoved:
		return s.Palette.Danger
	case app.ActionPaired:
		return s.Palette.TextMuted
	default:
		return s.Palette.Text
	}
}

// Summary counts what changes were done, for a line in the activity list.
func Summary(changes []app.Change) string {
	var added, removed, updated int
	for _, c := range changes {
		switch c.Action {
		case app.ActionAdded:
			added++
		case app.ActionRemoved:
			removed++
		case app.ActionUpdated:
			updated++
		}
	}
	var parts []string
	for _, p := range []struct {
		n    int
		verb string
	}{{added, "added"}, {updated, "updated"}, {removed, "removed"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.verb))
		}
	}
	if len(parts) == 0 {
		return "no changes to the lock"
	}
	return strings.Join(parts, ", ")
}

// ChangeList shows the changes of a lock, one on each line, and follows them. It
// says so when there are none.
func ChangeList(changes func() []app.Change) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		ui.Show(func() bool { return len(changes()) == 0 }, func() {
			ui.Text("No changes to the lock.").Style(s.TextColor(s.Palette.TextMuted))
		})
		ui.For(changes, func(c app.Change) string { return c.Key + "\x00" + c.Action }, func(c app.Change) {
			ui.Text(ChangeLine(c)).Style(s.FontSize(13), s.TextColor(ChangeColor(c)))
		})
	})
}
