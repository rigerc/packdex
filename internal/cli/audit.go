package cli

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
)

func (r *runner) auditCommand() *cobra.Command {
	var strict bool
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "Report risks: delisted, incompatible, missing mods, unpaired, licenses, disclosures",
		Args:  cobra.NoArgs,
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			res, warnings, err := d.Audit(ctx, r.env.Dir, strict)
			return result(res, warnings, err, auditText)
		})
	}
	cmd.Flags().BoolVar(&strict, "strict", false, "fail when anything is found")
	return cmd
}

func auditText(p *printer, res app.AuditResult) {
	for _, f := range res.Findings {
		p.line("%s: %s: %s", f.Key, f.Kind, clean(f.Detail))
	}
	p.line("%d entries, %d findings", res.Entries, len(res.Findings))
	if len(res.Unchecked) > 0 {
		p.line("delisting and disclosures from ModDex are unavailable for: %s", strings.Join(res.Unchecked, ", "))
	}
	if len(res.Unread) > 0 {
		p.line("what mods need of each other was not fully checked: %d jars were not read yet. Run packdex install, then audit again", len(res.Unread))
	}
	if len(res.Unlocked) > 0 {
		p.line("what mods need of each other was not checked: packdex.lock lacks %s", strings.Join(res.Unlocked, ", "))
	}
	if res.Unlisted {
		p.line("what mods need of each other was not checked: files/ has mod jars that packdex.lock does not list")
	}
}
