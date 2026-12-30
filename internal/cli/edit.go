package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

// editCommands are search, info, add, rm, update, pin, pair, why, audit.
func (r *runner) editCommands() []*cobra.Command {
	return []*cobra.Command{
		r.searchCommand(), r.infoCommand(), r.addCommand(), r.rmCommand(), r.updateCommand(),
		r.pinCommand(), r.pairCommand(), r.whyCommand(), r.auditCommand(),
	}
}

// result builds an Output. The text is printed on success, and for the two
// errors that are findings rather than failures.
func result[T any](data T, warnings []model.Warning, err error, write func(p *printer, data T)) (Output, error) {
	out := Output{Data: JSON[T]{data}, Text: nil, Warnings: warnings}
	switch {
	case err == nil, model.CodeOf(err) == model.CodeUpdatesFound, model.CodeOf(err) == model.CodeStrict:
		out.Text = text(func(p *printer) { write(p, data) })
	}
	return out, err
}

// clean keeps text from a service from moving the cursor.
func clean(s string) string { return strings.Map(printable, s) }

func changeLines(p *printer, changes []app.Change) {
	for _, c := range changes {
		name := c.Key
		if c.Dependency {
			name += " (dependency)"
		}
		if len(c.NeededBy) > 0 {
			name = c.Key + " (needed by " + strings.Join(c.NeededBy, ", ") + ")"
		}
		switch c.Action {
		case app.ActionAdded:
			p.line("added    %s %s from %s, pairing %s", name, clean(c.To), c.Source, c.Pairing)
		case app.ActionRemoved:
			p.line("removed  %s %s", name, clean(c.From))
		case app.ActionPaired:
			p.line("paired   %s: %s", name, c.Pairing)
		default:
			p.line("updated  %s %s -> %s, pairing %s", name, clean(c.From), clean(c.To), c.Pairing)
		}
	}
}
