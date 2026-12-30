package cli

import (
	"context"
	"io"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) diffCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "diff [git-ref]",
		Short: "Show a changelog of the lock since a commit (default HEAD)",
		Args:  cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			q := app.DiffRequest{WorkDir: r.env.Dir, Ref: ""}
			if len(args) == 1 {
				q.Ref = args[0]
			}
			res, warnings, err := d.Diff(ctx, q)
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: warnings}, err
			}
			return Output{
				Data: JSON[app.DiffResult]{res},
				Text: func(w io.Writer) error {
					_, err := io.WriteString(w, res.Markdown)
					return err
				},
				Warnings: warnings,
			}, nil
		})
	}
	return cmd
}
