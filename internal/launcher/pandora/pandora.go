// Package pandora implements the PandoraLauncher adapter (SPEC section 4.4).
// It only edits launcher instance files and invokes the launcher program; it
// never touches account files and never passes an offline account option.
package pandora

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

const (
	defaultProgram = "pandora_launcher"
	quickPlayName  = "__QUICKPLAY__"
)

// Launcher is the PandoraLauncher adapter.
type Launcher struct {
	rt        launcher.Runtime
	processes launcher.ProcessLister
	// settle is how long an open Pandora gets to notice a changed file.
	settle time.Duration
}

// New returns a PandoraLauncher adapter that uses rt to run the launcher.
func New(rt launcher.Runtime) *Launcher {
	return newWith(rt, launcher.ListProcesses)
}

// newWith is New with its own process lister, for tests.
func newWith(rt launcher.Runtime, processes launcher.ProcessLister) *Launcher {
	return &Launcher{rt: rt, processes: processes, settle: 500 * time.Millisecond}
}

// Name reports the launcher this adapter controls.
func (l *Launcher) Name() model.LauncherName {
	return model.LauncherPandora
}

// infoFile are the fields packdex uses from an instance's info_v1.json.
type infoFile struct {
	MinecraftVersion       string `json:"minecraft_version"`
	Loader                 string `json:"loader"`
	PreferredLoaderVersion string `json:"preferred_loader_version"`
	DisableFileSyncing     bool   `json:"disable_file_syncing"`
}

// Instances lists instances with list --json when the launcher knows that
// command, and otherwise reads instances/*/info_v1.json.
func (l *Launcher) Instances(ctx context.Context) ([]launcher.Instance, error) {
	dir, err := l.dataDir()
	if err != nil {
		return nil, err
	}
	help, err := l.help(ctx)
	if err != nil {
		return nil, err
	}
	if hasCommand(help, "list") {
		listed, listErr := l.listJSON(ctx)
		switch {
		case listErr == nil:
			return l.fromList(dir, listed), nil
		case ctx.Err() != nil, model.CodeOf(listErr) == model.CodeStateInvalid:
			return nil, listErr
		}
		// The launcher advertised list but the command failed; the files on
		// disk are still the fallback used by releases without the command.
	}
	return instancesFromDisk(dir)
}

// Create makes a new instance folder without overwriting an existing one. File
// syncing is disabled because it can replace options.txt or link folders.
func (l *Launcher) Create(_ context.Context, s launcher.Spec) (launcher.Instance, error) {
	if err := checkName(s.Name); err != nil {
		return launcher.Instance{}, err
	}
	if err := checkLoader(s.Loader); err != nil {
		return launcher.Instance{}, err
	}
	dir, err := l.dataDir()
	if err != nil {
		return launcher.Instance{}, err
	}
	instancesDir := filepath.Join(dir, "instances")
	if err := os.MkdirAll(instancesDir, 0o750); err != nil {
		return launcher.Instance{}, ioError("cannot create the Pandora instances folder", err)
	}
	instDir := filepath.Join(instancesDir, s.Name)
	if err := os.Mkdir(instDir, 0o750); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return launcher.Instance{}, &model.Error{
				Code: model.CodeConflict, Message: fmt.Sprintf("Pandora instance %q already exists", s.Name),
				Hint: "Choose another instance name or remove it in Pandora", Entries: nil, Err: nil,
			}
		}
		return launcher.Instance{}, ioError("cannot create the Pandora instance folder", err)
	}
	gameDir := filepath.Join(instDir, ".minecraft")
	if err := os.Mkdir(gameDir, 0o750); err != nil {
		_ = os.Remove(instDir)
		return launcher.Instance{}, ioError("cannot create the instance game folder", err)
	}
	info := map[string]any{
		"minecraft_version":    s.Minecraft,
		"loader":               s.Loader,
		"disable_file_syncing": true,
	}
	if s.LoaderVersion != "" {
		info["preferred_loader_version"] = s.LoaderVersion
	}
	data, err := json.Marshal(info)
	if err != nil {
		_ = os.RemoveAll(instDir)
		return launcher.Instance{}, ioError("cannot encode Pandora instance settings", err)
	}
	if err := writeAtomic(filepath.Join(instDir, "info_v1.json"), data, 0o644); err != nil {
		_ = os.RemoveAll(instDir)
		return launcher.Instance{}, ioError("cannot write Pandora instance settings", err)
	}
	return launcher.Instance{
		Name: s.Name, Path: gameDir, Minecraft: s.Minecraft, Loader: s.Loader, LoaderVersion: s.LoaderVersion,
	}, nil
}

// checkLoader refuses Quilt: Pandora would start the game without any loader.
func checkLoader(name string) error {
	if name != model.LoaderQuilt {
		return nil
	}
	return &model.Error{
		Code: model.CodeUsage, Message: "PandoraLauncher has no support for Quilt",
		Hint: "Use " + string(model.LauncherPrism) + " or " + string(model.LauncherCmdLauncher), Entries: nil, Err: nil,
	}
}

// SetVersions updates the Minecraft and loader fields in info_v1.json while
// keeping every other setting as it was.
func (l *Launcher) SetVersions(_ context.Context, i launcher.Instance, s launcher.Spec) error {
	root, err := l.instanceRoot(i)
	if err != nil {
		return err
	}
	if err := checkLoader(s.Loader); err != nil {
		return err
	}
	path := filepath.Join(root, "info_v1.json")
	data, err := os.ReadFile(path) //nolint:gosec // the checked instance name stays below the data folder
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return notFound(i.Name, err)
		}
		return ioError("cannot read Pandora instance settings", err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return stateError("Pandora instance settings are not valid JSON", err)
	}
	if doc == nil {
		return stateError("Pandora instance settings are not a JSON object", nil)
	}
	minecraft, err := json.Marshal(s.Minecraft)
	if err != nil {
		return ioError("cannot encode the Minecraft version", err)
	}
	loader, err := json.Marshal(s.Loader)
	if err != nil {
		return ioError("cannot encode the mod loader", err)
	}
	doc["minecraft_version"] = minecraft
	doc["loader"] = loader
	if s.LoaderVersion == "" {
		delete(doc, "preferred_loader_version")
	} else {
		version, err := json.Marshal(s.LoaderVersion)
		if err != nil {
			return ioError("cannot encode the loader version", err)
		}
		doc["preferred_loader_version"] = version
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return ioError("cannot encode Pandora instance settings", err)
	}
	mode := fs.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	if err := writeAtomic(path, out, mode); err != nil {
		return ioError("cannot write Pandora instance settings", err)
	}
	return nil
}

// Running reports whether the instance is running. Pandora moves mods/ to
// original_mods/ while the game runs, so that folder is the signal.
func (l *Launcher) Running(_ context.Context, i launcher.Instance) (launcher.RunState, error) {
	root, err := l.instanceRoot(i)
	if err != nil {
		return launcher.RunningUnknown, err
	}
	_, err = os.Stat(filepath.Join(root, "original_mods"))
	marker := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return launcher.RunningUnknown, nil
	}
	procs, perr := l.processes()
	if perr == nil && alive(filepath.Base(root), []string{filepath.Join(root, ".minecraft"), i.Path}, procs) {
		return launcher.RunningYes, nil
	}
	switch {
	case !marker:
		return launcher.RunningNo, nil
	case perr != nil:
		// Pandora moves mods/ to original_mods/ while the game runs, so
		// without a way to look at processes the folder has to be believed.
		return launcher.RunningYes, nil
	case launcher.AnyProcess(procs, isPandora):
		// The launcher is open and may be running the game itself.
		return launcher.RunningYes, nil
	default:
		// The folder is left behind when the launcher is killed. Nothing is
		// running, but the instance is not as Pandora left it either.
		return launcher.RunningUnknown, nil
	}
}

func isPandora(p launcher.Process) bool {
	return strings.Contains(launcher.ProcessBase(p), "pandora_launcher")
}

// alive reports whether the game of an instance is running: Pandora started
// with --run-instance for it, or a Java process in its game folder.
func alive(name string, gameDirs []string, procs []launcher.Process) bool {
	for _, p := range procs {
		if !isPandora(p) {
			continue
		}
		for n, arg := range p.Args {
			if arg == "--run-instance="+name || arg == "--run-instance" && n+1 < len(p.Args) && p.Args[n+1] == name {
				return true
			}
		}
	}
	for _, dir := range gameDirs {
		if dir != "" && launcher.JavaUsing(dir, procs) {
			return true
		}
	}
	return false
}

// Start asks Pandora to run an instance, optionally joining a world or server.
// Options the launcher's --help does not list are refused before launching.
func (l *Launcher) Start(ctx context.Context, i launcher.Instance, j launcher.Join) error {
	if err := checkName(i.Name); err != nil {
		return err
	}
	if j.World != "" && j.Server != "" {
		return usageError("choose either a world or a server, not both", "Start the instance without both --world and --server")
	}
	args := []string{"--run-instance", i.Name}
	if j.World != "" || j.Server != "" {
		help, err := l.help(ctx)
		if err != nil {
			return err
		}
		if j.World != "" {
			if !hasFlag(help, "--world") {
				return unsupported("--world", i.Name)
			}
			args = append(args, "--world", j.World)
		}
		if j.Server != "" {
			if !hasFlag(help, "--server") {
				return unsupported("--server", i.Name)
			}
			args = append(args, "--server", j.Server)
		}
	}
	cmd, err := l.command(ctx, args)
	if err != nil {
		return err
	}
	cmd.Stdin = l.rt.Stdin
	cmd.Stdout = l.rt.Stdout
	cmd.Stderr = l.rt.Stderr
	if err := cmd.Run(); err != nil {
		return &model.Error{
			Code: model.CodeInternal, Message: fmt.Sprintf("Pandora could not start instance %q", i.Name),
			Hint: "Check that Pandora is installed and signed in, then try again", Entries: nil, Err: err,
		}
	}
	return nil
}

// listEntry is one element of `list --json`; it carries no path.
type listEntry struct {
	Name      string `json:"name"`
	Minecraft string `json:"minecraft_version"`
	Loader    string `json:"loader"`
}

func (l *Launcher) listJSON(ctx context.Context) ([]listEntry, error) {
	base, err := l.base()
	if err != nil {
		return nil, err
	}
	args := append(append([]string{}, base[1:]...), "list", "--json")
	cmd := exec.CommandContext(ctx, base[0], args...) //nolint:gosec // an argument list; the program comes from the user's config
	cmd.Env = l.rt.Environ
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, &model.Error{
			Code: model.CodeInternal, Message: "Pandora could not list its instances",
			Hint: "Check that Pandora is installed and try again", Entries: nil, Err: err,
		}
	}
	var listed []listEntry
	if err := json.Unmarshal(stdout.Bytes(), &listed); err != nil {
		return nil, stateError("Pandora returned an unreadable instance list", err)
	}
	return listed, nil
}

func (l *Launcher) fromList(dir string, listed []listEntry) []launcher.Instance {
	instancesDir := filepath.Join(dir, "instances")
	out := make([]launcher.Instance, 0, len(listed))
	for _, entry := range listed {
		if entry.Name == "" || entry.Name == quickPlayName || checkName(entry.Name) != nil {
			continue
		}
		instDir := filepath.Join(instancesDir, entry.Name)
		inst := launcher.Instance{
			Name: entry.Name, Path: filepath.Join(instDir, ".minecraft"),
			Minecraft: entry.Minecraft, Loader: strings.ToLower(entry.Loader), LoaderVersion: "",
		}
		if info, err := readInfo(filepath.Join(instDir, "info_v1.json")); err == nil {
			if inst.Minecraft == "" {
				inst.Minecraft = info.MinecraftVersion
			}
			inst.LoaderVersion = info.PreferredLoaderVersion
		}
		out = append(out, inst)
	}
	sortInstances(out)
	return out
}

func instancesFromDisk(dir string) ([]launcher.Instance, error) {
	instancesDir := filepath.Join(dir, "instances")
	entries, err := os.ReadDir(instancesDir)
	if errors.Is(err, fs.ErrNotExist) {
		return []launcher.Instance{}, nil
	}
	if err != nil {
		return nil, ioError("cannot read the Pandora instances folder", err)
	}
	out := make([]launcher.Instance, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") || name == quickPlayName || checkName(name) != nil {
			continue
		}
		instDir := filepath.Join(instancesDir, name)
		info, err := readInfo(filepath.Join(instDir, "info_v1.json"))
		if err != nil {
			continue
		}
		out = append(out, launcher.Instance{
			Name: name, Path: filepath.Join(instDir, ".minecraft"),
			Minecraft: info.MinecraftVersion, Loader: strings.ToLower(info.Loader), LoaderVersion: info.PreferredLoaderVersion,
		})
	}
	sortInstances(out)
	return out, nil
}

func sortInstances(instances []launcher.Instance) {
	slices.SortStableFunc(instances, func(a, b launcher.Instance) int {
		lowerA, lowerB := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if lowerA != lowerB {
			return strings.Compare(lowerA, lowerB)
		}
		return strings.Compare(a.Name, b.Name)
	})
}

func readInfo(path string) (infoFile, error) {
	var info infoFile
	data, err := os.ReadFile(path) //nolint:gosec // the instance name is checked below the data folder
	if err != nil {
		return infoFile{}, err
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return infoFile{}, err
	}
	return info, nil
}

func (l *Launcher) help(ctx context.Context) (string, error) {
	base, err := l.base()
	if err != nil {
		return "", err
	}
	args := append(append([]string{}, base[1:]...), "--help")
	cmd := exec.CommandContext(ctx, base[0], args...) //nolint:gosec // an argument list; the program comes from the user's config
	cmd.Env = l.rt.Environ
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return "", &model.Error{
			Code: model.CodeInternal, Message: "cannot read Pandora's --help options",
			Hint: "Check the Pandora program in your config.toml", Entries: nil, Err: err,
		}
	}
	return out.String(), nil
}

func (l *Launcher) command(ctx context.Context, args []string) (*exec.Cmd, error) {
	base, err := l.base()
	if err != nil {
		return nil, err
	}
	full := append(append([]string{}, base[1:]...), args...)
	cmd := exec.CommandContext(ctx, base[0], full...) //nolint:gosec // an argument list; the program comes from the user's config
	cmd.Env = l.rt.Environ
	return cmd, nil
}

func (l *Launcher) base() ([]string, error) {
	base := l.rt.Options.Command
	if len(base) == 0 {
		return []string{defaultProgram}, nil
	}
	if base[0] == "" {
		return nil, usageError("the configured Pandora command is empty", "Set launchers.pandora.command to a program name or path")
	}
	return append([]string{}, base...), nil
}

func (l *Launcher) dataDir() (string, error) {
	if l.rt.Options.Dir != "" {
		dir, err := filepath.Abs(l.rt.Options.Dir)
		if err != nil {
			return "", ioError("cannot resolve the Pandora data folder", err)
		}
		return dir, nil
	}
	dir, err := launcher.DefaultDataDir(model.LauncherPandora)
	if err != nil {
		return "", err
	}
	return dir, nil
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
		return filepath.Dir(filepath.Clean(i.Path)), nil
	}
	return "", usageError("the Pandora instance has no name or folder", "Run packdex launcher list and try again")
}

func hasCommand(help, name string) bool {
	for line := range strings.SplitSeq(help, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == name {
			return true
		}
	}
	return false
}

func hasFlag(help, flag string) bool {
	for field := range strings.FieldsFuncSeq(help, func(r rune) bool {
		return unicode.IsSpace(r) || r == ',' || r == '(' || r == ')'
	}) {
		if field == flag || strings.HasPrefix(field, flag+"=") {
			return true
		}
	}
	return false
}

func checkName(name string) error {
	if err := model.CheckFilename(name); err != nil {
		return &model.Error{
			Code: model.CodeUsage, Message: fmt.Sprintf("invalid Pandora instance name %q", name),
			Hint: "Use a single folder name without slashes or control characters", Entries: nil, Err: err,
		}
	}
	if strings.HasPrefix(name, "-") {
		return &model.Error{
			Code: model.CodeUsage, Message: fmt.Sprintf("invalid Pandora instance name %q", name),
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
		Code: model.CodeInternal, Message: message, Hint: "Check the Pandora folder and permissions",
		Entries: nil, Err: err,
	}
}

func stateError(message string, err error) *model.Error {
	return &model.Error{
		Code: model.CodeStateInvalid, Message: message, Hint: "Fix or recreate the instance in Pandora",
		Entries: nil, Err: err,
	}
}

func notFound(name string, err error) *model.Error {
	return &model.Error{
		Code: model.CodeNotFound, Message: fmt.Sprintf("Pandora instance %q was not found", name),
		Hint: "Run packdex launcher list and link an existing instance", Entries: nil, Err: err,
	}
}

func usageError(message, hint string) *model.Error {
	return &model.Error{
		Code: model.CodeUsage, Message: message, Hint: hint, Entries: nil, Err: nil,
	}
}

func unsupported(option, name string) *model.Error {
	return &model.Error{
		Code:    model.CodeUsage,
		Message: fmt.Sprintf("this Pandora release does not support %s (requested for instance %q)", option, name),
		Hint:    fmt.Sprintf("Update Pandora, or start the instance without %s", option), Entries: nil, Err: nil,
	}
}
