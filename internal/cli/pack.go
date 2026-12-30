package cli

import "github.com/spf13/cobra"

// packCommands are init, repo, import, ls, install, capture, export, site,
// diff, config.
func (r *runner) packCommands() []*cobra.Command {
	return []*cobra.Command{
		r.initCommand(), r.repoCommand(), r.importCommand(), r.lsCommand(), r.installCommand(),
		r.captureCommand(), r.exportCommand(), r.siteCommand(), r.diffCommand(), r.configCommand(),
	}
}
