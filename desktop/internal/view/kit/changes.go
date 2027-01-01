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

// changeKind is a word for what happens to an entry, and its tone.
func changeKind(c app.Change) (Tone, string) {
	switch c.Action {
	case app.ActionAdded:
		return Good, "New"
	case app.ActionRemoved:
		return Bad, "Removed"
	case app.ActionPaired:
		return Neutral, "Paired"
	default:
		return Active, "Update"
	}
}

// changeVersions says from which version to which an entry goes.
func changeVersions(c app.Change) string {
	switch c.Action {
	case app.ActionAdded:
		return c.To
	case app.ActionRemoved:
		return c.From
	case app.ActionPaired:
		return ""
	default:
		return c.From + " → " + c.To
	}
}

func changeRow(c app.Change) {
	name := c.Name
	if name == "" {
		name = c.Key
	}
	tone, kind := changeKind(c)
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		Status(tone, kind)
		ui.Text(name).Style(s.FontWeight(s.Semibold))
		if c.Dependency {
			needed := "Dependency"
			if len(c.NeededBy) > 0 {
				needed = "needed by " + strings.Join(c.NeededBy, ", ")
			}
			ui.Text(needed).Style(Size(Caption), Muted)
		}
		ui.Spacer()
		if versions := changeVersions(c); versions != "" {
			ui.Text(versions).Style(Size(Caption), Muted)
		}
	})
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
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Show(func() bool { return len(changes()) == 0 }, func() {
			ui.Text("This changes nothing.").Style(s.TextColor(s.Palette.TextMuted))
		})
		ui.For(changes, func(c app.Change) string { return c.Key + "\x00" + c.Action }, changeRow)
	})
}
