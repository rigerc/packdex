package cli

import "github.com/spf13/cobra"

// packCommands are init, import, ls, install, capture, export, site,
// diff, java, memory, config.
func (r *runner) packCommands() []*cobra.Command {
	return []*cobra.Command{
		r.initCommand(), r.importCommand(), r.lsCommand(), r.installCommand(),
		r.captureCommand(), r.exportCommand(), r.siteCommand(), r.diffCommand(), r.javaCommand(), r.memoryCommand(), r.configCommand(),
	}
}
