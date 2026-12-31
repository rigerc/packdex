package cli

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/pkgio"
)

func (r *runner) exportCommand() *cobra.Command {
	q := app.ExportRequest{WorkDir: "", Target: "", Check: false, Strict: false, Progress: nil}
	cmd := &cobra.Command{
		Use:   "export [modrinth|curseforge|server|packdex]",
		Short: "Build a pack file for Modrinth, CurseForge, a server or packdex",
		Long: "Build a pack file into dist/. A packdex archive holds packdex.toml, packdex.lock, files/\n" +
			"and local jars, for packdex import and install. Other mods are downloaded by whoever installs it.",
		Args:      r.exactArgsOrAsk(1),
		ValidArgs: targetNames(),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			if len(args) == 0 {
				target, err := r.pickTarget(ctx)
				if err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
				args = []string{string(target)}
			}
			q.WorkDir, q.Target, q.Progress = r.env.Dir, pkgio.Target(args[0]), r.progress()
			report, err := d.Export(ctx, q)
			// Warnings have one place in the output; the report prints even on
			// failure, to show what is blocked.
			warnings := report.Warnings
			report.Warnings = nil
			return Output{
				Data: JSON[pkgio.Report]{report},
				Text: text(func(p *printer) {
					for _, b := range report.Bundled {
						p.line("bundled  %s (%s)", b.Key, b.File)
					}
					for _, b := range report.Blocked {
						p.line("blocked  %s: %s", b.Key, b.Reason)
					}
					needsKeyText(p, report.NeedsKey, report.Manual)
					switch {
					case report.Output != "":
						p.line("Wrote %s", report.Output)
					case err == nil:
						p.line("Check passed: %s export, %d bundled files", report.Target, len(report.Bundled))
					}
				}),
				Warnings: warnings,
			}, err
		})
	}
	cmd.Flags().BoolVar(&q.Check, "check", false, "report only; write nothing")
	cmd.Flags().BoolVar(&q.Strict, "strict", false, "treat license and pairing warnings as errors")
	return cmd
}

func targetNames() []string {
	var names []string
	for _, t := range pkgio.Targets() {
		names = append(names, string(t))
	}
	return names
}

// needsKeyText names the entries that need more than a download to install.
func needsKeyText(p *printer, key, manual []string) {
	if len(key) > 0 {
		p.line("needs a CurseForge API key to install: %s", strings.Join(key, ", "))
	}
	if len(manual) > 0 {
		p.line("to be downloaded by hand into jars/: %s", strings.Join(manual, ", "))
	}
}
