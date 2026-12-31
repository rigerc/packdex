package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

func (r *runner) captureCommand() *cobra.Command {
	var side string
	var options []string
	cmd := &cobra.Command{
		Use:   "capture [path...]",
		Short: "Copy files changed in the game back into the pack",
		Long: "Copy files changed in the game folder into files/. Without a path, only list\n" +
			"them; with prompts allowed, packdex then asks which of them to copy.\n\n" +
			"The options.txt of the pack keeps its own choice of settings: only their values are\n" +
			"copied. Without one it gets every setting but private ones, such as the last server.",
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			q := app.CaptureRequest{WorkDir: r.env.Dir, Side: model.Side(side), Paths: args, Options: options}
			res, err := d.Capture(q)
			if err == nil && len(q.Paths) == 0 && len(options) == 0 && len(res.Files) > 0 && r.mayAsk() {
				if q.Paths, err = r.pickCaptured(ctx, res.Files); err == nil && len(q.Paths) > 0 {
					res, err = d.Capture(q)
				}
			}
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: nil}, err
			}
			return Output{
				Data: JSON[app.CaptureResult]{res},
				Text: text(func(p *printer) {
					for _, f := range res.Files {
						p.line("%-8s %s -> %s", f.Status, f.Path, f.Dest)
					}
					switch {
					case len(res.Files) == 0:
						p.line("Nothing to capture in %s", res.GameDir)
					case res.Copied:
						p.line("Copied %d files into the pack", len(res.Files))
					default:
						p.line("Name the files or folders to copy them into the pack")
					}
				}),
				Warnings: nil,
			}, nil
		})
	}
	cmd.Flags().StringVar(&side, "side", "", "client (default) or server")
	cmd.Flags().StringArrayVar(&options, "option", nil, "also copy these settings of options.txt, such as 'key_key.jei.*'")
	return cmd
}
