package cli

import (
	"context"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

func (r *runner) memoryCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "memory",
		Short: "Estimate how much memory the pack needs",
		Long: "Estimate how much memory (maximum Java heap) the client and the server need, from\n" +
			"the number and size of the mods in packdex.lock. It is a rule of thumb: view\n" +
			"distance, players and single mods can need more.\n\n" +
			"launcher create and run server use the estimate when no memory is set, as far as\n" +
			"this computer allows. To set it yourself, use packdex java set --memory.\n\n" +
			"This command changes nothing.",
		Args: cobra.NoArgs,
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			res, warnings, err := d.Memory(ctx, app.MemoryRequest{
				WorkDir: r.env.Dir, Streams: r.launcherStreams(), Environ: r.env.Environ,
			})
			return javaResult(res, warnings, err, memoryText)
		})
	}
	return cmd
}

func memoryText(p *printer, res app.MemoryResult) {
	for _, s := range []struct {
		name string
		side app.MemorySide
	}{{"client", res.Client}, {"server", res.Server}} {
		p.line("%s  about %s for %d mods with %d MiB of jars", s.name, gib(s.side.Estimate), s.side.Mods, s.side.JarMiB)
		if m := s.side.Memory; m.From != app.JavaEstimate {
			p.line("        set to %s (%s)", gib(m.Value), m.From)
		} else if m.Value != s.side.Estimate {
			p.line("        %s is used on this computer", gib(m.Value))
		}
	}
	if c := res.Computer; c != nil {
		p.line("This computer has %s and can give the game up to %s", gib(c.Total), gib(c.Limit))
	}
	if i := res.Instance; i != nil {
		has := "an unknown amount"
		if i.Memory != "" {
			has = gib(i.Memory)
		}
		p.line("The %s instance %s has %s", i.Launcher, clean(i.Instance), has)
	}
}

// gib shows a memory size of packdex with one decimal at most.
func gib(size string) string {
	mib, err := model.ParseMemory(size)
	if err != nil {
		return size
	}
	const mibPerGiB = 1024
	return strings.TrimSuffix(strconv.FormatFloat(float64(mib)/mibPerGiB, 'f', 1, 64), ".0") + " GiB"
}
