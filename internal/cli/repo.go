package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/workspace"
)

func (r *runner) repoCommand() *cobra.Command {
	q := app.RepoRequest{}
	cmd := &cobra.Command{
		Use:   "repo [dir]",
		Short: "Create a workspace for several packs",
		Long: "Create a workspace for several packs: a packs folder, scripts, docs, GitHub\n" +
			"Actions, Git hooks that rebuild the site, and AGENTS.md and the packdex skill\n" +
			"for coding agents. Existing files are kept. The hooks are turned on only in a\n" +
			"repository that packdex initializes. With prompts allowed, packdex asks for the pin when this build has no\n" +
			"version to pin, and whether to add the Pages workflow.",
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
					for _, f := range foldSkills(res.Created) {
						p.line("  create %s", f)
					}
					for _, f := range foldSkills(res.Updated) {
						p.line("  update %s", f)
					}
					for _, f := range foldSkills(res.Skipped) {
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
					case res.HooksEnabled && res.DryRun:
						p.line("Would turn on Git hooks that rebuild website/ when packs change")
					case res.HooksEnabled:
						p.line("Git hooks rebuild website/ when packs change")
					case res.HooksPath != "" && !slices.ContainsFunc(warnings, hooksOff):
						p.line("To rebuild website/ when packs change: git config core.hooksPath %q", res.HooksPath)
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
	f.BoolVar(&q.NoSkills, "no-skills", false, "do not write the packdex skill for coding agents")
	f.BoolVar(&q.UpdateSkills, "update-skills", false, "bring an existing packdex skill up to date")
	f.BoolVar(&q.NoHooks, "no-hooks", false, "write no Git hooks that rebuild the site")
	f.BoolVar(&q.DryRun, "dry-run", false, "show what would happen and write nothing")
	return cmd
}

func hooksOff(w model.Warning) bool { return w.Code == app.WarnRepoHooks }

// foldSkills replaces the many files of each skill folder with one line.
func foldSkills(paths []string) []string {
	var out []string
	count := map[string]int{}
	for _, path := range paths {
		i := slices.IndexFunc(workspace.SkillDirs(), func(dir string) bool { return strings.HasPrefix(path, dir+"/") })
		if i < 0 {
			out = append(out, path)
			continue
		}
		count[workspace.SkillDirs()[i]]++
	}
	for _, dir := range workspace.SkillDirs() {
		if n := count[dir]; n > 0 {
			out = append(out, fmt.Sprintf("%s/ (files: %d)", dir, n))
		}
	}
	return out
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
