package cli

import "github.com/spf13/cobra"

// packCommands are init, repo, import, ls, install, capture, export, site,
// diff, java, memory, config.
func (r *runner) packCommands() []*cobra.Command {
	return append(r.packFlag(
		r.lsCommand(), r.installCommand(), r.captureCommand(), r.exportCommand(), r.siteCommand(),
		r.diffCommand(), r.javaCommand(), r.memoryCommand(),
	), r.initCommand(), r.repoCommand(), r.importCommand(), r.configCommand())
}
