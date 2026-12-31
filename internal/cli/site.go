package cli

import (
	"cmp"
	"context"
	"errors"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

const warnNotOpened model.Code = "not_opened"

func (r *runner) siteCommand() *cobra.Command {
	q := app.SiteRequest{WorkDir: "", Packs: nil, Output: "", Progress: nil}
	open := false
	cmd := &cobra.Command{
		Use:   "site [pack folder...]",
		Short: "Write a web page for a pack, or a site that compares several",
		Long: `Write a web page that shows what a pack is about and lists its mods, what they
need, and the config files it ships with their settings.

With several packs it also writes a front page that lists every project with the
packs that have it, and compares two packs or two versions of one.

The page goes into the folder website in the pack. To publish it, upload that
folder to any web host. A site with several packs belongs to none of them, so
name a folder for it with --output.

The name, version, summary and pack settings, such as the recommended memory, come
from packdex.toml, and the descriptions, icons and categories of the projects from
Modrinth and CurseForge. The page shows the settings in config files, so keep
passwords and tokens out of files/. The lock must be up to date.`,
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		// Everything on the page is public, so no credential is needed.
		return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			q.WorkDir, q.Progress = r.env.Dir, r.progress()
			q.Packs = args
			if len(args) > 1 && q.Output == "" && r.mayAsk() {
				// At end of input the default stands.
				folder, err := r.prompts().Input(ctx,
					"Folder for the site with these "+strconv.Itoa(len(args))+" packs", app.SiteFolder)
				if err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
				q.Output = folder
			}
			result, warnings, err := d.Site(ctx, q)
			opened := false
			if err == nil && open {
				if openErr := r.open(result); openErr != nil {
					warnings = append(warnings, model.Warning{Code: warnNotOpened, Message: "cannot open the page in a browser: " + openErr.Error(), Entries: nil})
				} else {
					opened = true
				}
			}
			return Output{
				Data: JSON[app.SiteResult]{result},
				Text: text(func(p *printer) {
					if err != nil {
						return
					}
					if n := len(result.Pages); n > 1 {
						p.line("Your site with %d packs is ready: %s", n, result.Output)
					} else {
						p.line("Your page is ready: %s", result.Output)
					}
					if opened {
						p.line("Opening it in your browser.")
					} else {
						p.line("To see it, open index.html in that folder, or add --open.")
					}
					p.line("To publish it, upload that folder to a web host.")
				}),
				Warnings: warnings,
			}, err
		})
	}
	cmd.Flags().StringVar(&q.Output, "output", "", "folder for the page (default: website in the pack; needed for several packs)")
	cmd.Flags().BoolVar(&open, "open", false, "show the page in your browser")
	return cmd
}

// open shows the front page, or the only page.
func (r *runner) open(result app.SiteResult) error {
	if r.env.Open == nil {
		return errors.New("there is no browser here")
	}
	return r.env.Open(cmp.Or(result.Front, result.Pages[0].Path))
}
