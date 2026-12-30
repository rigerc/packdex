package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) siteCommand() *cobra.Command {
	q := app.SiteRequest{WorkDir: "", Pack: "", Output: "", Progress: nil}
	cmd := &cobra.Command{
		Use:   "site [pack folder]",
		Short: "Write a web page that shows what a pack is about and lists its mods",
		Long: `Write a web page that shows what a pack is about and lists its mods, what they
need, and the paths of its config files.

The page is a folder of plain files for any web host. Its name, version and
summary come from packdex.toml, and the descriptions, icons and categories of
the projects from Modrinth and CurseForge. It never shows the contents of config
files. The lock must be up to date.`,
		Args: cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		// Everything on the page is public, so no credential is needed.
		return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			q.WorkDir, q.Progress = r.env.Dir, r.progress()
			if len(args) > 0 {
				q.Pack = args[0]
			}
			result, warnings, err := d.Site(ctx, q)
			return Output{
				Data: JSON[app.SiteResult]{result},
				Text: text(func(p *printer) {
					for _, page := range result.Pages {
						p.line("Wrote %s", page.Path)
					}
				}),
				Warnings: warnings,
			}, err
		})
	}
	cmd.Flags().StringVar(&q.Output, "output", "", "folder for the page (default: dist/site in the pack)")
	return cmd
}
