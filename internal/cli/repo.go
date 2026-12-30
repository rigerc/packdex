package cli

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

func (r *runner) repoCommand() *cobra.Command {
	q := app.RepoRequest{}
	cmd := &cobra.Command{
		Use:   "repo [dir]",
		Short: "Create a workspace for several packs",
		Long: "Create a workspace for several packs: a packs folder, scripts, docs and GitHub\n" +
			"Actions. Existing files are kept. With prompts allowed, packdex asks for the pin\n" +
			"when this build has no version to pin, and whether to add the Pages workflow.",
		Args: cobra.MaximumNArgs(1),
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
			if r.mayAsk() {
				if err := r.askRepo(ctx, d, &q); err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
			}
			res, warnings, err := d.Repo(ctx, q)
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: nil}, err
			}
			// The warning says then that Git is missing.
			noGit := slices.ContainsFunc(warnings, func(w model.Warning) bool { return w.Code == app.WarnRepoGit })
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
					} else if !q.NoGit && !noGit {
						p.line("Kept the existing Git repository")
					}
					switch {
					case q.NoCI:
					case res.Pin == "":
						p.line("No packdex pin: CI installs nothing until --pin names a tag or commit")
					default:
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

// askRepo asks for what no flag gave and the folder does not hold yet. The
// defaults are those of a run without prompts: no pin and no Pages workflow.
func (r *runner) askRepo(ctx context.Context, d *app.Deps, q *app.RepoRequest) error {
	missing, err := d.RepoMissing(*q)
	if err != nil {
		return err
	}
	if missing.Pin {
		q.Pin, err = r.prompts().Input(ctx, "packdex tag or commit that CI installs (empty: set it later with --pin)", "")
		if err != nil {
			return err
		}
	}
	if missing.Pages {
		q.Pages, err = r.prompts().Confirm(ctx, "Add a workflow that publishes a public web page of the packs on GitHub Pages?")
	}
	return err
}
