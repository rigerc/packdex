package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) siteCommand() *cobra.Command {
	q := app.SiteRequest{WorkDir: "", Packs: nil, Output: "", Progress: nil}
	cmd := &cobra.Command{
		Use:   "site [pack folder...]",
		Short: "Write a web page for a pack, or a site that compares several",
		Long: `Write a web page that shows what a pack is about and lists its mods, what they
need, and the paths of its config files.

With several packs it also writes a front page that lists every project with the
packs that have it, and compares two packs or two versions of one.

The page is a folder of plain files for any web host. Its name, version and
summary come from packdex.toml, and the descriptions, icons and categories of
the projects from Modrinth and CurseForge. It never shows the contents of config
files. The lock must be up to date.`,
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		// Everything on the page is public, so no credential is needed.
		return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			q.WorkDir, q.Progress = r.env.Dir, r.progress()
			q.Packs = args
			result, warnings, err := d.Site(ctx, q)
			return Output{
				Data: JSON[app.SiteResult]{result},
				Text: text(func(p *printer) {
					if result.Front != "" {
						p.line("Wrote %s", result.Front)
					}
					for _, page := range result.Pages {
						p.line("Wrote %s", page.Path)
					}
				}),
				Warnings: warnings,
			}, err
		})
	}
	cmd.Flags().StringVar(&q.Output, "output", "", "folder for the pages (default: dist/site in the pack, or in the current folder for several)")
	return cmd
}
