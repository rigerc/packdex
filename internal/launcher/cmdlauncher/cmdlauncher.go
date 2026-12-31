// Package cmdlauncher implements the cmd-launcher adapter (SPEC section 4.4).
// It runs the launcher program for creation and starts, edits instance.toml
// directly for version changes, and never touches account files.
package cmdlauncher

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

	"github.com/pelletier/go-toml/v2"
	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

const defaultProgram = "cmd-launcher"

// Launcher is the cmd-launcher adapter.
type Launcher struct {
	rt launcher.Runtime
}

// New returns a cmd-launcher adapter that uses rt to run the launcher.
func New(rt launcher.Runtime) *Launcher {
	return &Launcher{rt: rt}
}

// Name reports the launcher this adapter controls.
func (l *Launcher) Name() model.LauncherName {
	return model.LauncherCmdLauncher
}

// instanceConfig are the instance.toml fields packdex reads and writes.
type instanceConfig struct {
	GameVersion      string `toml:"game_version"`
	ModLoader        string `toml:"mod_loader"`
	ModLoaderVersion string `toml:"mod_loader_version,omitempty"`
}

// Instances lists instance folders that have a readable instance.toml.
func (l *Launcher) Instances(_ context.Context) ([]launcher.Instance, error) {
	dir, err := l.dataDir()
	if err != nil {
		return nil, err
	}
	instancesDir := filepath.Join(dir, "instances")
	entries, err := os.ReadDir(instancesDir)
	if errors.Is(err, fs.ErrNotExist) {
		return []launcher.Instance{}, nil
	}
	if err != nil {
		return nil, ioError("cannot read the cmd-launcher instances folder", err)
	}
	out := make([]launcher.Instance, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		instDir := filepath.Join(instancesDir, entry.Name())
		cfg, err := readConfig(filepath.Join(instDir, "instance.toml"))
		if err != nil {
			continue
		}
		out = append(out, launcher.Instance{
			Name: entry.Name(), Path: instDir,
			Minecraft: cfg.GameVersion, Loader: cfg.ModLoader, LoaderVersion: cfg.ModLoaderVersion,
		})
	}
	slices.SortStableFunc(out, func(a, b launcher.Instance) int {
		lowerA, lowerB := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if lowerA != lowerB {
			return strings.Compare(lowerA, lowerB)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

// Create asks cmd-launcher to create an instance, refusing any name that
// already exists in the instances folder.
func (l *Launcher) Create(ctx context.Context, s launcher.Spec) (launcher.Instance, error) {
	if err := checkName(s.Name); err != nil {
		return launcher.Instance{}, err
	}
	dir, err := l.dataDir()
	if err != nil {
		return launcher.Instance{}, err
	}
	instDir := filepath.Join(dir, "instances", s.Name)
	if _, err := os.Lstat(instDir); err == nil {
		return launcher.Instance{}, existsError(s.Name)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return launcher.Instance{}, ioError("cannot check the cmd-launcher instance folder", err)
	}
	base, err := l.base()
	if err != nil {
		return launcher.Instance{}, err
	}
	args := append([]string{}, base[1:]...)
	if l.rt.Options.Dir != "" {
		args = append(args, "--dir", dir)
	}
	args = append(args, "instance", "create", s.Name, "-l", s.Loader, "-v", s.Minecraft)
	if s.LoaderVersion != "" {
		args = append(args, "--loader-version", s.LoaderVersion)
	}
	cmd := exec.CommandContext(ctx, base[0], args...) //nolint:gosec // an argument list; the program comes from the user's config
	cmd.Env = l.rt.Environ
	cmd.Stdin = l.rt.Stdin
	cmd.Stdout = l.rt.Stdout
	cmd.Stderr = l.rt.Stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return launcher.Instance{}, existsError(s.Name)
		}
		return launcher.Instance{}, &model.Error{
			Code: model.CodeInternal, Message: fmt.Sprintf("cmd-launcher could not create instance %q", s.Name),
			Hint: "Check that cmd-launcher is installed and signed in, then try again", Entries: nil, Err: err,
		}
	}
	cfg, err := readConfig(filepath.Join(instDir, "instance.toml"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return launcher.Instance{
				Name: s.Name, Path: instDir, Minecraft: s.Minecraft, Loader: s.Loader, LoaderVersion: s.LoaderVersion,
			}, nil
		}
		return launcher.Instance{}, stateError("cmd-launcher created an unreadable instance.toml", err)
	}
	return launcher.Instance{
		Name: s.Name, Path: instDir, Minecraft: cfg.GameVersion, Loader: cfg.ModLoader, LoaderVersion: cfg.ModLoaderVersion,
	}, nil
}

// SetVersions updates game_version, mod_loader and mod_loader_version in
// instance.toml while keeping the other settings and comments.
func (l *Launcher) SetVersions(_ context.Context, i launcher.Instance, s launcher.Spec) error {
	root, err := l.instanceRoot(i)
	if err != nil {
		return err
	}
	path := filepath.Join(root, "instance.toml")
	data, err := os.ReadFile(path) //nolint:gosec // the checked instance name stays below the data folder
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return notFound(i.Name, err)
		}
		return ioError("cannot read the cmd-launcher instance configuration", err)
	}
	out, err := updateTOML(data, s.Minecraft, s.Loader, s.LoaderVersion)
	if err != nil {
		return stateError("cmd-launcher instance.toml is not valid TOML", err)
	}
	mode := fs.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	if err := writeAtomic(path, out, mode); err != nil {
		return ioError("cannot write the cmd-launcher instance configuration", err)
	}
	return nil
}

// Running cannot be determined from cmd-launcher's files, so it reports
// unknown and lets the caller warn and continue.
func (l *Launcher) Running(_ context.Context, _ launcher.Instance) (launcher.RunState, error) {
	return launcher.RunningUnknown, nil
}

// Start runs cmd-launcher in the foreground until the game exits.
func (l *Launcher) Start(ctx context.Context, i launcher.Instance, j launcher.Join) error {
	if err := checkName(i.Name); err != nil {
		return err
	}
	if j.World != "" && j.Server != "" {
		return usageError("choose either a world or a server, not both", "Start the instance without both --world and --server")
	}
	base, err := l.base()
	if err != nil {
		return err
	}
	args := append([]string{}, base[1:]...)
	if l.rt.Options.Dir != "" {
		dir, err := l.dataDir()
		if err != nil {
			return err
		}
		args = append(args, "--dir", dir)
	}
	args = append(args, "start", i.Name)
	if j.World != "" {
		args = append(args, "--world", j.World)
	}
	if j.Server != "" {
		args = append(args, "--server", j.Server)
	}
	cmd := exec.CommandContext(ctx, base[0], args...) //nolint:gosec // an argument list; the program comes from the user's config
	cmd.Env = l.rt.Environ
	cmd.Stdin = l.rt.Stdin
	cmd.Stdout = l.rt.Stdout
	cmd.Stderr = l.rt.Stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &model.Error{
			Code: model.CodeInternal, Message: fmt.Sprintf("cmd-launcher exited while running instance %q", i.Name),
			Hint: "Read the launcher's output above for the cause", Entries: nil, Err: err,
		}
	}
	return nil
}

func readConfig(path string) (instanceConfig, error) {
	var cfg instanceConfig
	data, err := os.ReadFile(path) //nolint:gosec // the instance name is checked below the data folder
	if err != nil {
		return instanceConfig{}, err
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return instanceConfig{}, err
	}
	return cfg, nil
}

func updateTOML(data []byte, minecraft, loaderName, loaderVersion string) ([]byte, error) {
	var check instanceConfig
	if err := toml.Unmarshal(data, &check); err != nil {
		return nil, err
	}
	newline := "\n"
	text := string(data)
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
		text = strings.ReplaceAll(text, "\r\n", "\n")
	}
	lines := strings.Split(text, "\n")
	firstTable := len(lines)
	for index, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			firstTable = index
			break
		}
	}
	root := lines[:firstTable]
	rest := lines[firstTable:]
	seen := map[string]bool{}
	targets := map[string]string{
		"game_version": minecraft, "mod_loader": loaderName, "mod_loader_version": loaderVersion,
	}
	for index, line := range root {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, _, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value, wanted := targets[key]
		if !wanted {
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		root[index] = indent + key + " = " + quoteTOML(value)
		seen[key] = true
	}
	var missing []string
	for _, key := range []string{"game_version", "mod_loader", "mod_loader_version"} {
		if !seen[key] {
			missing = append(missing, key+" = "+quoteTOML(targets[key]))
		}
	}
	if len(missing) > 0 {
		pos := len(root)
		for pos > 0 && strings.TrimSpace(root[pos-1]) == "" {
			pos--
		}
		newRoot := append([]string{}, root[:pos]...)
		newRoot = append(newRoot, missing...)
		newRoot = append(newRoot, root[pos:]...)
		root = newRoot
	}
	outLines := append(append([]string{}, root...), rest...)
	out := strings.Join(outLines, "\n")
	if newline == "\r\n" {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return []byte(out), nil
}

func quoteTOML(value string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range value {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func (l *Launcher) base() ([]string, error) {
	base := l.rt.Options.Command
	if len(base) == 0 {
		return []string{defaultProgram}, nil
	}
	if base[0] == "" {
		return nil, usageError("the configured cmd-launcher command is empty", "Set launchers.cmd-launcher.command to a program name or path")
	}
	return append([]string{}, base...), nil
}

func (l *Launcher) dataDir() (string, error) {
	if l.rt.Options.Dir != "" {
		dir, err := filepath.Abs(l.rt.Options.Dir)
		if err != nil {
			return "", ioError("cannot resolve the cmd-launcher data folder", err)
		}
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", &model.Error{
			Code: model.CodeInternal, Message: "cannot find the user's home folder",
			Hint: "Set launchers.cmd-launcher.dir in config.toml", Entries: nil, Err: err,
		}
	}
	return filepath.Join(home, ".minecraft"), nil
}

func (l *Launcher) instanceRoot(i launcher.Instance) (string, error) {
	if i.Name != "" {
		if err := checkName(i.Name); err != nil {
			return "", err
		}
		dir, err := l.dataDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "instances", i.Name), nil
	}
	if i.Path != "" {
		return filepath.Clean(i.Path), nil
	}
	return "", usageError("the cmd-launcher instance has no name or folder", "Run packdex launcher list and try again")
}

func checkName(name string) error {
	if err := model.CheckFilename(name); err != nil {
		return &model.Error{
			Code: model.CodeUsage, Message: fmt.Sprintf("invalid cmd-launcher instance name %q", name),
			Hint: "Use a single folder name without slashes or control characters", Entries: nil, Err: err,
		}
	}
	if strings.HasPrefix(name, "-") {
		return &model.Error{
			Code: model.CodeUsage, Message: fmt.Sprintf("invalid cmd-launcher instance name %q", name),
			Hint: "An instance name cannot start with -", Entries: nil, Err: nil,
		}
	}
	return nil
}

func writeAtomic(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // already gone after rename
	_, err = tmp.Write(data)
	err = errors.Join(err, tmp.Chmod(mode), tmp.Sync(), tmp.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func ioError(message string, err error) *model.Error {
	return &model.Error{
		Code: model.CodeInternal, Message: message, Hint: "Check the cmd-launcher folder and permissions",
		Entries: nil, Err: err,
	}
}

func stateError(message string, err error) *model.Error {
	return &model.Error{
		Code: model.CodeStateInvalid, Message: message, Hint: "Fix or recreate the instance in cmd-launcher",
		Entries: nil, Err: err,
	}
}

func notFound(name string, err error) *model.Error {
	return &model.Error{
		Code: model.CodeNotFound, Message: fmt.Sprintf("cmd-launcher instance %q was not found", name),
		Hint: "Run packdex launcher list and link an existing instance", Entries: nil, Err: err,
	}
}

func existsError(name string) *model.Error {
	return &model.Error{
		Code: model.CodeConflict, Message: fmt.Sprintf("cmd-launcher instance %q already exists", name),
		Hint: "Choose another instance name or remove it in cmd-launcher", Entries: nil, Err: nil,
	}
}

func usageError(message, hint string) *model.Error {
	return &model.Error{
		Code: model.CodeUsage, Message: message, Hint: hint, Entries: nil, Err: nil,
	}
}
