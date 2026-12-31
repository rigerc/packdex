package cli

import (
	"context"
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

func (r *runner) javaCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "java",
		Short: "Show and change the pack's memory and JVM flags",
		Long: "Show the memory and JVM flags that the pack recommends, for the client and the\n" +
			"server, and where each value comes from.\n\n" +
			"The pack's settings are in packdex.toml and go to everyone who uses the pack.\n" +
			".packdex/local.toml overrides them on this computer, one field at a time; its\n" +
			"flags replace the pack's list.\n\n" +
			"Where no memory is set, launcher create and run server use the estimate of\n" +
			"packdex memory.",
		Args: cobra.NoArgs,
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return r.doLocal(cmd, func(_ context.Context, d *app.Deps) (Output, error) {
			res, warnings, err := d.Java(r.env.Dir)
			return javaResult(res, warnings, err, func(p *printer, res app.JavaResult) {
				p.line("Client")
				javaLines(p, res.Client)
				p.line("Server")
				javaLines(p, res.Server)
			})
		})
	}
	cmd.AddCommand(r.javaSet(), r.javaUnset())
	return cmd
}

// javaResult is result, without data after a failure: nothing was read.
func javaResult[T any](data T, warnings []model.Warning, err error, write func(p *printer, data T)) (Output, error) {
	if err != nil {
		return Output{Data: nil, Text: nil, Warnings: warnings}, err
	}
	return result(data, warnings, nil, write)
}

func (r *runner) javaSet() *cobra.Command {
	var memory, minMemory string
	var local, server bool
	cmd := &cobra.Command{
		Use:   "set [-- <JVM flag>...]",
		Short: "Change memory or JVM flags",
		Long: "Change the memory or JVM flags of one side. What you leave out stays as it is.\n\n" +
			"JVM flags go after -- and replace the whole list. Only -XX:+Name, -XX:-Name and\n" +
			"-XX:Name=number are allowed, and none that can run a program, load code or use a\n" +
			"file, since packs are shared. Use --memory for the heap size, not a flag.\n\n" +
			"An empty value removes one setting: --memory \"\", or -- \"\" for the flags. Nothing\n" +
			"after -- means no flags at all; with --local that switches off the pack's flags.\n\n" +
			"The first settings raise packdex.toml to format 3, which older versions of\n" +
			"packdex cannot read.",
		Example: "  packdex java set --memory 10G --min-memory 512M\n" +
			"  packdex java set -- -XX:+UseZGC -XX:+ZGenerational\n" +
			"  packdex java set --local --memory 6G\n" +
			"  packdex java set --server --memory 8G",
		Args: func(cmd *cobra.Command, args []string) error {
			if dash := cmd.ArgsLenAtDash(); len(args) > 0 && dash != 0 {
				return errors.New("java set takes JVM flags only after --")
			}
			return nil
		},
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		q := app.JavaSetRequest{
			Dir: "", Side: javaSide(server), Local: local, Memory: nil, MinMemory: nil,
			Flags: append([]string{}, args...), SetFlags: cmd.ArgsLenAtDash() >= 0,
		}
		if len(args) == 1 && args[0] == "" {
			q.Flags = nil
		}
		if cmd.Flags().Changed("memory") {
			q.Memory = &memory
		}
		if cmd.Flags().Changed("min-memory") {
			q.MinMemory = &minMemory
		}
		return r.doLocal(cmd, func(_ context.Context, d *app.Deps) (Output, error) {
			q.Dir = r.env.Dir // known only now: --dir may change it
			res, warnings, err := d.JavaSet(q)
			return javaResult(res, warnings, err, javaChangeText)
		})
	}
	f := cmd.Flags()
	f.StringVar(&memory, "memory", "", "maximum heap, such as 10G or 6144M")
	f.StringVar(&minMemory, "min-memory", "", "starting heap, such as 512M")
	javaPlaceFlags(cmd, &local, &server)
	return cmd
}

func (r *runner) javaUnset() *cobra.Command {
	var local, server bool
	cmd := &cobra.Command{
		Use:   "unset",
		Short: "Remove the memory and JVM flags of one side",
		Args:  cobra.NoArgs,
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return r.doLocal(cmd, func(_ context.Context, d *app.Deps) (Output, error) {
			res, warnings, err := d.JavaUnset(r.env.Dir, javaSide(server), local)
			return javaResult(res, warnings, err, javaChangeText)
		})
	}
	javaPlaceFlags(cmd, &local, &server)
	return cmd
}

func javaPlaceFlags(cmd *cobra.Command, local, server *bool) {
	cmd.Flags().BoolVar(local, "local", false, "change .packdex/local.toml, for this computer only")
	cmd.Flags().BoolVar(server, "server", false, "change the server side instead of the client")
}

func javaSide(server bool) model.Side {
	if server {
		return model.SideServer
	}
	return model.SideClient
}

func javaChangeText(p *printer, res app.JavaChange) {
	if res.Changed {
		p.line("Changed %s", res.File)
	} else {
		p.line("No changes: %s already has these settings", res.File)
	}
	if res.Format != 0 {
		p.line("packdex.toml now has format %d, which older versions of packdex cannot read", res.Format)
	}
	p.line("Now for the %s:", res.Side)
	javaLines(p, res.Effective)
}

func javaLines(p *printer, v app.JavaView) {
	flags := strings.Join(v.Flags.Value, " ")
	if flags == "" {
		flags = "none"
	}
	for _, f := range []struct {
		name, value string
		from        app.JavaOrigin
	}{
		{"memory", v.Memory.Value, v.Memory.From}, {"min_memory", v.MinMemory.Value, v.MinMemory.From},
		{"flags", flags, v.Flags.From},
	} {
		if f.from == app.JavaUnset {
			p.line("  %-10s  not set", f.name)
			continue
		}
		p.line("  %-10s  %s (%s)", f.name, f.value, f.from)
	}
}
