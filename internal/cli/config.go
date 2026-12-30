package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/userconfig"
)

// maxSecret bounds what is read from stdin as a value.
const maxSecret = 64 << 10

func (r *runner) configCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Read and change your settings",
		Args:  cobra.NoArgs,
		RunE:  r.help,
	}
	cmd.AddCommand(r.configSet(), r.configGet(), r.configList(), r.configPath())
	return cmd
}

func (r *runner) configSet() *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> [value...]",
		Short: `Change a setting; "" removes it`,
		Long: "Change a setting. Credentials are saved in the system keyring, never in a file.\n" +
			"Leave out the value of a credential to type it at a hidden prompt or pipe it\n" +
			"in, which keeps it out of the shell history.\n" +
			"For java_paths and launchers.<name>.command, give one item per argument.",
		// Not cobra.RangeArgs: its message would be fine, but an unquoted secret
		// with spaces must not be echoed either.
		Args: func(_ *cobra.Command, args []string) error {
			// List settings take one item per argument.
			if len(args) < 1 || len(args) > 2 && !isListItem(args[0]) {
				return errors.New("config set takes a key and at most one value")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
				none := Output{Data: nil, Text: nil, Warnings: nil}
				value, err := r.configValue(args)
				if err != nil {
					return none, err
				}
				entry, err := d.ConfigSet(ctx, args[0], value)
				if err != nil {
					return none, err
				}
				return Output{
					Data: JSON[app.ConfigEntry]{entry},
					Text: text(func(p *printer) {
						if entry.Value == "" {
							p.line("Removed %s", entry.Key)
							return
						}
						p.line("%s = %s", entry.Key, entry.Value)
					}),
					Warnings: nil,
				}, nil
			})
		},
	}
}

// isListItem reports whether a setting's value is a list, one item per argument.
func isListItem(key string) bool {
	if key == "java_paths" {
		return true
	}
	canonical, _, err := userconfig.Lookup(key)
	return err == nil && strings.HasPrefix(canonical, "launchers.") && strings.HasSuffix(canonical, ".command")
}

// configValue returns the value argument, or reads a credential.
func (r *runner) configValue(args []string) (string, error) {
	if len(args) >= 2 {
		return strings.Join(args[1:], string(os.PathListSeparator)), nil
	}
	key, secret, err := userconfig.Lookup(args[0])
	if err != nil {
		return "", err
	}
	missing := &model.Error{Code: model.CodeUsage, Message: key + " needs a value", Hint: "", Entries: nil, Err: nil}
	if !secret {
		return "", missing
	}
	var value string
	if f, ok := r.env.Stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) { // #nosec G115 -- file descriptors are small
		_, _ = fmt.Fprint(r.env.Stderr, key+": ")
		typed, err := term.ReadPassword(int(f.Fd())) // #nosec G115 -- as above
		_, _ = fmt.Fprintln(r.env.Stderr)
		if err != nil {
			return "", &model.Error{Code: model.CodeUsage, Message: "cannot read the value", Hint: "", Entries: nil, Err: err}
		}
		value = string(typed)
	} else if r.env.Stdin != nil {
		line, err := bufio.NewReader(io.LimitReader(r.env.Stdin, maxSecret)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", &model.Error{Code: model.CodeUsage, Message: "cannot read the value", Hint: "", Entries: nil, Err: err}
		}
		value = line
	}
	// Removing takes an explicit "", so a failed pipe does not erase a key.
	if value = strings.TrimSpace(value); value == "" {
		return "", missing
	}
	return value, nil
}

func (r *runner) configGet() *cobra.Command {
	return &cobra.Command{
		Use:   "get <key>",
		Short: "Show one setting",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Only a credential needs the keyring.
			run := r.doLocal
			if _, secret, err := userconfig.Lookup(args[0]); err == nil && secret {
				run = r.do
			}
			return run(cmd, func(_ context.Context, d *app.Deps) (Output, error) {
				entry, err := d.ConfigGet(args[0])
				if err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
				return Output{
					Data:     JSON[app.ConfigEntry]{entry},
					Text:     text(func(p *printer) { p.line("%s", entry.Value) }),
					Warnings: nil,
				}, nil
			})
		},
	}
}

func (r *runner) configList() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Show all settings; credentials are not printed",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return r.do(cmd, func(_ context.Context, d *app.Deps) (Output, error) {
				entries, err := d.ConfigList()
				if err != nil {
					return Output{Data: nil, Text: nil, Warnings: nil}, err
				}
				return Output{
					Data: JSON[[]app.ConfigEntry]{entries},
					Text: text(func(p *printer) {
						for _, e := range entries {
							note := ""
							if e.Environment {
								note = " (from the environment or a flag)"
							} else if e.Keyring {
								note = " (from the system keyring)"
							}
							p.line("%s = %s%s", e.Key, e.Value, note)
						}
					}),
					Warnings: nil,
				}, nil
			})
		},
	}
}

func (r *runner) configPath() *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "Show where config.toml is",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return r.doLocal(cmd, func(_ context.Context, d *app.Deps) (Output, error) {
				return Output{
					Data: JSON[struct {
						Path string `json:"path"`
					}]{struct {
						Path string `json:"path"`
					}{d.ConfigPath}},
					Text:     text(func(p *printer) { p.line("%s", d.ConfigPath) }),
					Warnings: nil,
				}, nil
			})
		},
	}
}
