package cli

import (
	"context"
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

func (r *runner) launcherStreams() app.LauncherStreams {
	stdout := r.env.Stdout
	if r.json {
		stdout = r.env.Stderr
	}
	return app.LauncherStreams{Stdin: r.env.Stdin, Stdout: stdout, Stderr: r.env.Stderr}
}

func (r *runner) launcherCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "launcher",
		Short: "Find, link or create a launcher instance",
		Args:  cobra.NoArgs,
		RunE:  r.help,
	}
	cmd.AddCommand(r.launcherList(), r.launcherLink(), r.launcherCreate())
	return cmd
}

func (r *runner) launcherList() *cobra.Command {
	q := app.LauncherListRequest{}
	cmd := &cobra.Command{
		Use:   "list [launcher]",
		Short: "List the instances of a launcher",
		Long: "List the instances of a launcher. Without a name, the pack's linked launcher\n" +
			"is used, else prism. The linked instance is marked.",
		Args: cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 1 {
			q.Launcher = args[0]
		}
		return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			q.WorkDir, q.Environ, q.Streams = r.env.Dir, r.env.Environ, r.launcherStreams()
			res, err := d.LauncherList(ctx, q)
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: nil}, err
			}
			return Output{
				Data: JSON[app.LauncherListResult]{res},
				Text: text(func(p *printer) {
					if len(res.Instances) == 0 {
						p.line("No %s instances found", res.Launcher)
						return
					}
					for _, inst := range res.Instances {
						note := ""
						if inst.Linked {
							note = " (linked)"
						}
						p.line("%s\t%s\tMinecraft %s, %s %s%s", inst.Name, inst.Path,
							showVersion(inst.Minecraft), showLoader(inst.Loader), showVersion(inst.LoaderVersion), note)
					}
				}),
				Warnings: nil,
			}, nil
		})
	}
	return cmd
}

func (r *runner) launcherLink() *cobra.Command {
	q := app.LauncherLinkRequest{}
	cmd := &cobra.Command{
		Use:   "link [launcher] [instance]",
		Short: "Link an existing launcher instance to this pack",
		Long: "Link an existing instance to this pack for packdex play. The link is kept in\n" +
			".packdex/local.toml, which is not for Git. Memory and JVM flags of the instance\n" +
			"stay as they are; packdex says when they differ from the pack's.",
		Args: r.exactArgsOrAsk(2),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			if err := d.UsePack(r.env.Dir); err != nil {
				return Output{Data: nil, Text: nil, Warnings: nil}, err
			}
			launcher, instance, err := r.askLauncherInstance(ctx, d, args, false)
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: nil}, err
			}
			q.Launcher, q.Instance = launcher, instance
			q.WorkDir, q.Environ, q.Streams = r.env.Dir, r.env.Environ, r.launcherStreams()
			res, warnings, err := d.LauncherLink(ctx, q)
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: warnings}, err
			}
			return Output{
				Data: JSON[app.LauncherLinkResult]{res},
				Text: text(func(p *printer) {
					p.line("Linked %s instance %s at %s (Minecraft %s, %s %s)",
						res.Launcher, res.Instance, res.Path, showVersion(res.Minecraft), showLoader(res.Loader), showVersion(res.LoaderVersion))
				}),
				Warnings: warnings,
			}, nil
		})
	}
	return cmd
}

func (r *runner) launcherCreate() *cobra.Command {
	q := app.LauncherCreateRequest{}
	cmd := &cobra.Command{
		Use:   "create [launcher] [instance]",
		Short: "Create a launcher instance for this pack",
		Long: "Create an instance with the pack's Minecraft and loader versions, without\n" +
			"overwriting anything, and link it to this pack for packdex play. The client\n" +
			"settings of packdex java are written into it, with the estimate of packdex memory\n" +
			"when the pack sets no memory.",
		Args: r.exactArgsOrAsk(2),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			if err := d.UsePack(r.env.Dir); err != nil {
				return Output{Data: nil, Text: nil, Warnings: nil}, err
			}
			launcher, instance, err := r.askLauncherInstance(ctx, d, args, true)
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: nil}, err
			}
			q.Launcher, q.Instance = launcher, instance
			q.WorkDir, q.Environ, q.Streams = r.env.Dir, r.env.Environ, r.launcherStreams()
			res, warnings, err := d.LauncherCreate(ctx, q)
			if err != nil {
				return Output{Data: nil, Text: nil, Warnings: warnings}, err
			}
			return Output{
				Data: JSON[app.LauncherLinkResult]{res},
				Text: text(func(p *printer) {
					p.line("Created %s instance %s at %s (Minecraft %s, %s %s)",
						res.Launcher, res.Instance, res.Path, showVersion(res.Minecraft), showLoader(res.Loader), showVersion(res.LoaderVersion))
					if res.Java != nil {
						javaApplied(p, res.Instance, *res.Java)
					}
				}),
				Warnings: warnings,
			}, nil
		})
	}
	return cmd
}

func (r *runner) playCommand() *cobra.Command {
	q := app.PlayRequest{}
	cmd := &cobra.Command{
		Use:   "play",
		Short: "Install this pack and start the game",
		Long: "Install the client side of this pack and start the game.\n\n" +
			"A pack that is linked to a launcher instance with packdex launcher link or\n" +
			"create is installed into it, and the launcher starts it. The launcher owns the\n" +
			"account, Java and the game process. An instance that packdex created also gets\n" +
			"the client settings of packdex java, except where you changed them in the\n" +
			"launcher. When no memory is set and the instance has less than packdex memory\n" +
			"estimates, play warns and changes nothing.\n\n" +
			"Without a link, packdex starts the game itself, as an offline player: there is\n" +
			"no sign-in, you still need to own Minecraft, and servers that check accounts\n" +
			"refuse you. So far this works for NeoForge on Linux on x86-64; for other packs\n" +
			"packdex asks which instance to link. The pack is installed into run/client,\n" +
			"Minecraft and NeoForge into a folder that all packs share, and play waits until\n" +
			"the game ends. A pack that was played once starts again without a network. When\n" +
			"the exact Java version is not installed, play downloads Eclipse Adoptium's\n" +
			"Temurin JRE into the shared folder and reuses it afterwards.",
		Args: cobra.NoArgs,
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		for name, value := range map[string]string{"launcher": q.Launcher, "player": q.Player} {
			if cmd.Flags().Changed(name) && value == "" {
				return errors.New("--" + name + " is empty")
			}
		}
		if q.Prepare && (q.Detach || q.World != "" || q.Server != "") {
			return errors.New("--prepare does not start the game, so it takes no --detach, --world or --server")
		}
		return r.do(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
			q.WorkDir, q.Environ, q.Streams = r.env.Dir, r.env.Environ, r.launcherStreams()
			q.Progress = r.progress()
			// --yes does not reach this: only the user can accept the EULA.
			if r.mayAsk() {
				q.Confirm = r.confirmEULA
			}
			var created []model.Warning
			// Flags that contradict each other fail before anything is asked.
			if r.mayAsk() && (q.World == "" || q.Server == "") {
				var err error
				if created, err = r.askForPlay(ctx, d, &q); err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
			}
			res, warnings, err := d.Play(ctx, q)
			warnings = append(created, warnings...)
			out := Output{Data: nil, Text: nil, Warnings: warnings}
			// A game that ended badly still has a result.
			if err != nil && !res.Started {
				return out, err
			}
			out.Data = JSON[app.PlayResult]{res}
			if err == nil {
				out.Text = text(func(p *printer) { playText(p, res, q.Prepare) })
			}
			return out, err
		})
	}
	f := cmd.Flags()
	f.StringVar(&q.World, "world", "", "start in this world")
	f.StringVar(&q.Server, "server", "", "join this server address")
	f.BoolVar(&q.Frozen, "frozen", false, "fail instead of updating a stale lock")
	f.BoolVar(&q.IgnoreMissingMods, "ignore-missing-mods", false, "start although a jar needs a mod that the pack lacks")
	f.StringVar(&q.Launcher, "launcher", "", "packdex for its own launcher, or the pack's linked launcher")
	f.StringVar(&q.Player, "player", "", "the player's name for this run, instead of player_name")
	f.BoolVar(&q.AcceptEULA, "accept-eula", false, "accept Minecraft's EULA")
	f.BoolVar(&q.Prepare, "prepare", false, "get everything to play without a network, and do not start")
	f.BoolVar(&q.Detach, "detach", false, "return once the game has started")
	return cmd
}

// askForPlay asks what play lacks: an instance for a pack that packdex cannot
// start itself, or else the player's name, which is saved.
func (r *runner) askForPlay(ctx context.Context, d *app.Deps, q *app.PlayRequest) ([]model.Warning, error) {
	linked, err := d.LauncherLinked(r.env.Dir)
	if err != nil {
		return nil, err
	}
	own := q.Launcher == string(model.LauncherPackdex)
	if !own && (q.Launcher != "" || linked) {
		return nil, nil
	}
	supported, err := d.OwnLauncherSupports(r.env.Dir)
	if err != nil {
		return nil, err
	}
	if !supported {
		// Flags of the own launcher ask for it, and Play says why it cannot.
		if own || q.Prepare || q.Detach || q.Player != "" || q.AcceptEULA {
			return nil, nil
		}
		return r.linkInstance(ctx, d)
	}
	if q.Prepare || q.Player != "" || d.Config.PlayerName != "" {
		return nil, nil
	}
	name, err := r.prompts().Input(ctx, "Player name (3 to 16 of A-Z, a-z, 0-9 and _; no sign-in)", "")
	if err != nil || name == "" {
		return nil, err // Play says that the name is missing
	}
	if _, err := d.ConfigSet(ctx, "player_name", name); err != nil {
		return nil, err
	}
	q.Player = name
	return nil, nil
}

func playText(p *printer, res app.PlayResult, prepared bool) {
	own := res.Launcher == string(model.LauncherPackdex)
	if res.Updated {
		p.line("Updated instance %s to Minecraft %s and %s %s", res.Instance,
			showVersion(res.Minecraft), showLoader(res.Loader), showVersion(res.LoaderVersion))
	}
	javaApplied(p, res.Instance, res.Java)
	if res.Changed {
		p.line("Installed %d changes into %s", len(res.Actions), res.Path)
	} else {
		p.line("No changes: %s is up to date", res.Path)
	}
	switch {
	case !own:
		p.line("Started %s instance %s", res.Launcher, res.Instance)
	case prepared:
		p.line("Prepared Minecraft %s with %s %s: it now starts without a network",
			res.Minecraft, showLoader(res.Loader), res.LoaderVersion)
	case res.Game == nil:
	case res.Game.ExitCode == nil:
		p.line("Started Minecraft as %s (process %d); its output goes to %s", res.Game.Player, res.Game.PID, res.Game.Log)
	case res.Game.Stopped != nil && *res.Game.Stopped:
		p.line("Stopped the game; its output is in %s", res.Game.Log)
	default:
		p.line("The game ended; its output is in %s", res.Game.Log)
	}
}

// javaApplied reports a change of the instance's Java settings.
func javaApplied(p *printer, instance string, j app.LauncherJava) {
	if !j.Updated {
		return
	}
	var parts []string
	if j.Memory != "" {
		memory := "memory " + j.Memory
		if j.Estimated {
			memory += " (estimate)"
		}
		parts = append(parts, memory)
	}
	if j.MinMemory != "" {
		parts = append(parts, "min_memory "+j.MinMemory)
	}
	if j.Flags != nil {
		flags := strings.Join(*j.Flags, " ")
		if flags == "" {
			flags = "none"
		}
		parts = append(parts, "flags "+flags)
	}
	if len(parts) > 0 {
		p.line("Applied the pack's Java settings to instance %s: %s", instance, strings.Join(parts, ", "))
	}
	if len(j.Removed) > 0 {
		p.line("Switched off in instance %s, since the pack no longer sets it: %s", instance, strings.Join(j.Removed, ", "))
	}
}

// showLoader names an instance's loader. Some launchers do not tell it.
func showLoader(name string) string {
	if name == "" {
		return "loader"
	}
	return loader.Display(name)
}

func showVersion(v string) string {
	if v == "" {
		return "(unknown)"
	}
	return v
}
