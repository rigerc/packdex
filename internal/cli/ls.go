package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

func (r *runner) lsCommand() *cobra.Command {
	var side, typ string
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List the entries of the pack",
		Args:  cobra.NoArgs,
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return r.doLocal(cmd, func(_ context.Context, d *app.Deps) (Output, error) {
			res, warnings, err := d.List(app.ListRequest{WorkDir: r.env.Dir, Side: model.Side(side), Type: model.Type(typ)})
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: warnings}, err
			}
			return Output{Data: JSON[app.ListResult]{res}, Text: listText(res), Warnings: warnings}, nil
		})
	}
	cmd.Flags().StringVar(&side, "side", "", "only entries of this side: client or server")
	cmd.Flags().StringVar(&typ, "type", "", "only this type: mod, resourcepack or shader")
	return cmd
}

func listText(res app.ListResult) func(io.Writer) error {
	return func(w io.Writer) error {
		if len(res.Entries) == 0 {
			_, err := fmt.Fprintln(w, "No entries")
			return err
		}
		table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		rows := []string{"KEY\tVERSION\tSIDE\tSOURCE\tPAIRING\tNOTES"}
		dash := func(s string) string {
			if s == "" {
				return "-"
			}
			// Versions come from the platforms; they must not move the cursor.
			return strings.Map(printable, s)
		}
		for _, e := range res.Entries {
			var notes []string
			if e.Dependency {
				notes = append(notes, "dependency")
			}
			if e.Optional {
				notes = append(notes, "optional")
			}
			if e.Minecraft != "" {
				notes = append(notes, "for Minecraft "+e.Minecraft)
			}
			if !e.Locked {
				notes = append(notes, "not locked")
			}
			rows = append(rows, strings.Join([]string{
				e.Key, dash(e.Version), dash(string(e.Side)), dash(string(e.Source)), dash(string(e.Pairing)),
				strings.Join(notes, ", "),
			}, "\t"))
		}
		for _, row := range rows {
			if _, err := fmt.Fprintln(table, strings.TrimRight(row, "\t")); err != nil {
				return err
			}
		}
		return table.Flush()
	}
}

// printable replaces control characters.
func printable(r rune) rune {
	if r < 0x20 || (r >= 0x7f && r < 0xa0) {
		return '?'
	}
	return r
}
