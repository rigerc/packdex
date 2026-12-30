package cli

import (
	"context"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) repoCommand() *cobra.Command {
	q := app.RepoRequest{}
	cmd := &cobra.Command{
		Use:   "repo [dir]",
		Short: "Create a workspace for several packs",
		Args:  cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			q.Dir = filepath.Clean(r.env.Dir)
			if len(args) == 1 {
				q.Dir = args[0]
				if !filepath.IsAbs(q.Dir) {
					q.Dir = filepath.Join(r.env.Dir, q.Dir)
				}
			}
			q.Environ = r.env.Environ
			res, warnings, err := d.Repo(ctx, q)
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: nil}, err
			}
			return Output{
				Data: JSON[app.RepoResult]{res},
				Text: text(func(p *printer) {
					verb := "Wrote"
					if res.DryRun {
						verb = "Would write"
					}
					p.line("%s %d files into %s", verb, len(res.Created)+len(res.Updated), res.Dir)
					for _, f := range res.Created {
						p.line("  create %s", f)
					}
					for _, f := range res.Updated {
						p.line("  update %s", f)
					}
					for _, f := range res.Skipped {
						p.line("  keep   %s", f)
					}
					if res.GitInitialized {
						if res.DryRun {
							p.line("Would run git init")
						} else {
							p.line("Initialized a Git repository")
						}
					} else if !q.NoGit {
						p.line("Kept the existing Git repository")
					}
					if res.Pin == "" {
						p.line("No packdex pin: CI installs nothing until --pin names a tag or commit")
					} else {
						p.line("CI installs packdex %s", res.Pin)
					}
					p.line("Next: packdex init packs/<name> --minecraft <version>")
				}),
				Warnings: warnings,
			}, nil
		})
	}
	f := cmd.Flags()
	f.BoolVar(&q.Pages, "pages", false, "also add the GitHub Pages workflow; it publishes")
	f.StringVar(&q.Pin, "pin", "", "packdex tag or commit that CI installs (default: this packdex's version)")
	f.BoolVar(&q.NoCI, "no-ci", false, "write no GitHub Actions workflows")
	f.BoolVar(&q.NoGit, "no-git", false, "do not run git init")
	f.BoolVar(&q.DryRun, "dry-run", false, "show what would happen and write nothing")
	return cmd
}
