package cli

import (
	"bufio"
	"context"
	"errors"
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
		Use:   "set [key] [value...]",
		Short: `Change a setting; "" removes it`,
		Long: "Change a setting. Credentials are saved in the system keyring, never in a file.\n" +
			"Leave out the value of a credential to type it at a hidden prompt or pipe it\n" +
			"in, which keeps it out of the shell history. With prompts allowed, packdex asks\n" +
			"for any other key or value that is left out.\n" +
			"For java_paths and launchers.<name>.command, give one item per argument.",
		// Not cobra.RangeArgs: its message would be fine, but an unquoted secret
		// with spaces must not be echoed either.
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 && r.mayAsk() {
				return nil // the picker asks for the setting
			}
			// List settings take one item per argument.
			if len(args) < 1 || len(args) > 2 && !isListItem(args[0]) {
				return errors.New("config set takes a key and at most one value")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.doLocal(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
				none := Output{Data: nil, Text: nil, Warnings: nil}
				if len(args) == 0 {
					key, err := r.pickSetting(ctx)
					if err != nil {
						return none, err
					}
					args = []string{key}
				}
				value, err := r.configValue(ctx, d, args)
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

// credentialKind says how the value of a credential is read.
type credentialKind int

const (
	askCredential  credentialKind = iota // a terminal, and prompts are allowed
	denyCredential                       // a terminal, but prompts are not allowed
	pipeCredential                       // piped input, read as it is
)

// credentialHow decides where the value comes from: a terminal asks, a terminal
// without prompts refuses without reading, and a pipe is read as it is. stdin
// alone decides the terminal: a prompt on it would be invisible when stderr is
// not a terminal too, so mayAsk is false and the value is not read.
func credentialHow(stdinTerminal bool, mayAsk bool) credentialKind {
	switch {
	case stdinTerminal && mayAsk:
		return askCredential
	case stdinTerminal:
		return denyCredential
	default:
		return pipeCredential
	}
}

// stdinTerminalFile reports whether stdin is a real terminal, which the hidden
// prompt of a credential needs. A simulated terminal from a test cannot echo
// one back, so the check stays on the file itself.
func (r *runner) stdinTerminalFile() bool {
	f, ok := r.env.Stdin.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) // #nosec G115 -- file descriptors are small
}

// configValue returns the value argument, reads a credential, or asks.
func (r *runner) configValue(ctx context.Context, d *app.Deps, args []string) (string, error) {
	if len(args) >= 2 {
		return strings.Join(args[1:], string(os.PathListSeparator)), nil
	}
	key, secret, err := userconfig.Lookup(args[0])
	if err != nil {
		return "", err
	}
	missing := &model.Error{Code: model.CodeUsage, Message: key + " needs a value", Hint: "", Entries: nil, Err: nil}
	if !secret {
		if !r.mayAsk() {
			return "", missing
		}
		value, err := r.askSetting(ctx, d, key)
		if err == nil && value == "" {
			err = missing
		}
		return value, err
	}
	var value string
	switch credentialHow(r.stdinTerminalFile(), r.mayAsk()) {
	case askCredential:
		value, err = r.prompts().Secret(ctx, key)
		if err != nil {
			return "", err
		}
	case denyCredential:
		// A prompt nobody can see must not read either: the command would
		// look hung while it waits for a value.
		return "", &model.Error{
			Code: model.CodeUsage, Message: key + " needs a value",
			Hint: "Type it in a terminal (without --json, --yes or --no-input), set the environment variable " +
				envName(key) + ", or pipe it in: echo <value> | packdex config set " + args[0],
			Entries: nil, Err: nil,
		}
	case pipeCredential:
		if r.env.Stdin != nil {
			line, perr := bufio.NewReader(io.LimitReader(r.env.Stdin, maxSecret)).ReadString('\n')
			if perr != nil && !errors.Is(perr, io.EOF) {
				return "", &model.Error{Code: model.CodeUsage, Message: "cannot read the value", Hint: "", Entries: nil, Err: perr}
			}
			value = line
		}
	}
	// Removing takes an explicit "", so a failed pipe does not erase a key.
	if value = strings.TrimSpace(value); value == "" {
		return "", missing
	}
	return value, nil
}

// askSetting asks for the value of a setting. An empty answer keeps the current
// one, unless that comes from the environment: it must not end up in the file.
func (r *runner) askSetting(ctx context.Context, d *app.Deps, key string) (string, error) {
	entry, err := d.ConfigGet(key)
	if err != nil {
		return "", err
	}
	if entry.Environment {
		entry.Value = ""
	}
	label := key
	if isListItem(key) {
		label += " (separate items with " + string(os.PathListSeparator) + ")"
	}
	return r.prompts().Input(ctx, label, entry.Value)
}

// envName is the variable that also gives a credential.
func envName(key string) string {
	return strings.ToUpper(strings.TrimPrefix(key, "credentials."))
}

func (r *runner) configGet() *cobra.Command {
	return &cobra.Command{
		Use:   "get [key]",
		Short: "Show one setting",
		Args:  r.exactArgsOrAsk(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Only a credential needs the keyring. A pick may be one.
			run := r.doLocal
			if len(args) == 0 {
				run = r.do
			} else if _, secret, err := userconfig.Lookup(args[0]); err == nil && secret {
				run = r.do
			}
			return run(cmd, func(ctx context.Context, d *app.Deps) (Output, error) {
				if len(args) == 0 {
					picked, err := r.pickSetting(ctx)
					if err != nil {
						return Output{Data: nil, Text: nil, Warnings: nil}, err
					}
					args = []string{picked}
				}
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
