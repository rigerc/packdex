package launcher

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/rigerc/packdex/internal/model"
)

// Factory builds one launcher adapter from its runtime.
type Factory func(Runtime) Launcher

// Registry maps launcher names to factories. It holds no global state; the
// caller creates one and registers the adapters it supports.
type Registry struct {
	factories map[model.LauncherName]Factory
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{factories: map[model.LauncherName]Factory{}}
}

// Register adds an adapter factory.
func (r *Registry) Register(name model.LauncherName, f Factory) {
	if r.factories == nil {
		r.factories = map[model.LauncherName]Factory{}
	}
	r.factories[name] = f
}

// Lookup returns the factory of name.
func (r *Registry) Lookup(name model.LauncherName) (Factory, bool) {
	f, ok := r.factories[name]
	return f, ok
}

// Names lists the registered launchers in plan order.
func (r *Registry) Names() []model.LauncherName {
	var names []model.LauncherName
	for _, name := range model.LauncherNames() {
		if _, ok := r.factories[name]; ok {
			names = append(names, name)
		}
	}
	return names
}

// ParseName checks a launcher name from a command line or local.toml.
func ParseName(s string) (model.LauncherName, error) {
	name := model.LauncherName(s)
	if slices.Contains(model.LauncherNames(), name) {
		return name, nil
	}
	names := make([]string, 0, len(model.LauncherNames()))
	for _, n := range model.LauncherNames() {
		names = append(names, string(n))
	}
	return "", &model.Error{
		Code: model.CodeUsage, Message: fmt.Sprintf("unknown launcher %q", s),
		Hint: "Use one of " + strings.Join(names, ", "), Entries: nil, Err: nil,
	}
}

// CheckInstanceName checks an instance ID or folder name. It must be one safe
// path segment, so it cannot leave the launcher's instances folder. The error
// code is CodeUsage.
func CheckInstanceName(name string) error {
	if err := model.CheckFilename(name); err != nil {
		return &model.Error{
			Code: model.CodeUsage, Message: fmt.Sprintf("invalid instance name %q", name),
			Hint: "Use a plain folder name without path separators or reserved characters", Entries: nil, Err: err,
		}
	}
	return nil
}

// CheckCommand checks a configured command as a program and leading arguments.
func CheckCommand(command []string) error {
	if len(command) == 0 {
		return &model.Error{Code: model.CodeUsage, Message: "the launcher command is empty", Hint: "Set launchers.<name>.command in config.toml", Entries: nil, Err: nil}
	}
	for _, arg := range command {
		if arg == "" || strings.ContainsFunc(arg, unicode.IsControl) {
			return &model.Error{Code: model.CodeUsage, Message: "the launcher command has an empty or invalid argument", Hint: "Set launchers.<name>.command in config.toml", Entries: nil, Err: nil}
		}
	}
	return nil
}

// Command returns the configured program and arguments, or defaultProgram.
func Command(opts Options, defaultProgram string) ([]string, error) {
	cmd := opts.Command
	if len(cmd) == 0 {
		cmd = []string{defaultProgram}
	}
	if err := CheckCommand(cmd); err != nil {
		return nil, err
	}
	return slices.Clone(cmd), nil
}

// secretVars are credentials packdex uses or could use. A launcher and the game
// it starts must not receive them.
var secretVars = []string{
	"CURSEFORGE_API_KEY", "MODDEX_TOKEN", "GITHUB_TOKEN",
	"CF_API_KEY", "MODRINTH_TOKEN", "GH_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN",
}

// CleanEnv removes packdex credentials from an environment. The result is never
// nil, since os/exec treats nil as inheriting everything.
func CleanEnv(base []string) []string {
	env := make([]string, 0, len(base))
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		if !slices.ContainsFunc(secretVars, func(secret string) bool { return strings.EqualFold(secret, name) }) {
			env = append(env, entry)
		}
	}
	return env
}

// RunCommand runs a program with an argument list, never through a shell, and
// with packdex's credentials removed from its environment.
func RunCommand(ctx context.Context, rt Runtime, args []string) error {
	if len(args) == 0 {
		return &model.Error{Code: model.CodeUsage, Message: "no launcher program to run", Hint: "Set launchers.<name>.command in config.toml", Entries: nil, Err: nil}
	}
	if err := CheckCommand(args); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...) //nolint:gosec // an argument list, never a shell
	cmd.Stdin, cmd.Stdout, cmd.Stderr = rt.Stdin, rt.Stdout, rt.Stderr
	base := rt.Environ
	if base == nil {
		base = os.Environ()
	}
	cmd.Env = CleanEnv(base)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			return ctx.Err()
		}
		return &model.Error{
			Code: model.CodeInternal, Message: "cannot run " + args[0],
			Hint: "Install the launcher or set its command in config.toml", Entries: nil, Err: err,
		}
	}
	return nil
}

// ReadInstances lists the entries of an instances folder, none when it does not
// exist. Windows also says "not found" for a file in its place, which is an
// error on every system.
func ReadInstances(dir string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		if _, statErr := os.Stat(dir); statErr != nil {
			return nil, nil
		}
	}
	return entries, err
}

// DataDir returns Options.Dir, or the platform default for name.
func DataDir(name model.LauncherName, opts Options) (string, error) {
	if opts.Dir != "" {
		if !filepath.IsAbs(opts.Dir) {
			return "", &model.Error{
				Code: model.CodeUsage, Message: "the launcher data folder must be an absolute path",
				Hint: "Set launchers." + string(name) + ".dir in config.toml", Entries: nil, Err: nil,
			}
		}
		return filepath.Clean(opts.Dir), nil
	}
	return DefaultDataDir(name)
}
