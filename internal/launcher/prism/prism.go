// Package prism drives Prism Launcher (SPEC section 4.4). Packdex only reads
// and writes instance metadata and starts the launcher; Prism keeps the account,
// Java and the game process.
package prism

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

const (
	defaultProgram = "prismlauncher"
	configName     = "prismlauncher.cfg"
	packName       = "mmc-pack.json"
	instanceCfg    = "instance.cfg"
)

// Prism is the Prism Launcher adapter.
type Prism struct {
	rt        launcher.Runtime
	processes launcher.ProcessLister
}

// New returns the Prism adapter for rt. Tests pass their own process lister.
func New(rt launcher.Runtime) *Prism { return newPrism(rt, launcher.ListProcesses) }

func newPrism(rt launcher.Runtime, processes launcher.ProcessLister) *Prism {
	return &Prism{rt: rt, processes: processes}
}

// Name implements launcher.Launcher.
func (p *Prism) Name() model.LauncherName { return model.LauncherPrism }

func fail(code model.Code, hint string, cause error, format string, args ...any) error {
	return &model.Error{Code: code, Message: fmt.Sprintf(format, args...), Hint: hint, Entries: nil, Err: cause}
}

func ioFail(cause error, format string, args ...any) error {
	return fail(model.CodeInternal, "Check the folder's permissions and free space", cause, format, args...)
}

// dataDir is the Prism data folder from config.toml or the platform default.
func (p *Prism) dataDir() (string, error) { return launcher.DataDir(model.LauncherPrism, p.rt.Options) }

// requireDataDir checks that the Prism data folder exists.
func requireDataDir(data string) error {
	info, err := os.Stat(data)
	if errors.Is(err, fs.ErrNotExist) {
		return fail(model.CodeNotFound, "Set launchers.prism.dir in config.toml, or start Prism Launcher once",
			nil, "Prism Launcher folder %s was not found", data)
	}
	if err != nil {
		return ioFail(err, "cannot read %s", data)
	}
	if !info.IsDir() {
		return fail(model.CodeNotFound, "Set launchers.prism.dir in config.toml", nil, "%s is not a folder", data)
	}
	return nil
}

// readInstanceDir returns InstanceDir from Prism's prismlauncher.cfg, or "".
func readInstanceDir(data string) (string, error) {
	path := filepath.Join(data, configName)
	content, err := os.ReadFile(path) //nolint:gosec // a launcher file inside the configured data folder
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", ioFail(err, "cannot read %s", path)
	}
	section := ""
	for _, line := range strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "["); ok {
			if name, _, cut := strings.Cut(rest, "]"); cut {
				section = strings.TrimSpace(name)
			}
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found || section != "General" || !strings.EqualFold(strings.TrimSpace(key), "InstanceDir") {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' && value[len(value)-1] == '"' || value[0] == '\'' && value[len(value)-1] == '\'') {
			value = value[1 : len(value)-1]
		}
		if value == "" {
			continue
		}
		if !filepath.IsAbs(value) {
			value = filepath.Join(data, filepath.FromSlash(value))
		}
		return filepath.Clean(value), nil
	}
	return "", nil
}

func (p *Prism) instancesDir(data string) (string, error) {
	custom, err := readInstanceDir(data)
	if err != nil {
		return "", err
	}
	if custom != "" {
		return custom, nil
	}
	return filepath.Join(data, "instances"), nil
}

// instanceGameDir is minecraft, or .minecraft when only that exists.
func instanceGameDir(instDir string) string {
	minecraft := filepath.Join(instDir, "minecraft")
	if info, err := os.Stat(minecraft); err == nil && info.IsDir() {
		return minecraft
	}
	dot := filepath.Join(instDir, ".minecraft")
	if info, err := os.Stat(dot); err == nil && info.IsDir() {
		return dot
	}
	return minecraft
}

type packComponent struct {
	UID     string `json:"uid"`
	Version string `json:"version"`
}

// packDocument is one mmc-pack.json document. Prism stores other components
// and settings in it, so the unknown fields stay as they were.
type packDocument map[string]any

// components maps loader names to the uid of Prism's component. They are what
// makes an instance a modded one.
func components() map[string]string {
	return map[string]string{
		model.LoaderNeoForge: "net.neoforged",
		model.LoaderFabric:   "net.fabricmc.fabric-loader",
		model.LoaderQuilt:    "org.quiltmc.quilt-loader",
	}
}

// loaderUID is the component of a loader that Prism can install.
func loaderUID(name string) (string, error) {
	uid, ok := components()[name]
	if !ok {
		return "", fail(model.CodeUsage, "Use another launcher", nil, "packdex cannot set up the loader %q in Prism Launcher", name)
	}
	return uid, nil
}

func readVersions(instDir string) (minecraft string, found model.Loader, err error) {
	path := filepath.Join(instDir, packName)
	data, rerr := os.ReadFile(path) //nolint:gosec // an instance file inside the launcher's data folder
	if errors.Is(rerr, fs.ErrNotExist) {
		return "", found, nil
	}
	if rerr != nil {
		return "", found, ioFail(rerr, "cannot read %s", path)
	}
	var doc struct {
		Components []packComponent `json:"components"`
	}
	if jerr := json.Unmarshal(data, &doc); jerr != nil {
		return "", found, fail(model.CodeStateInvalid, "Fix the instance in Prism Launcher",
			jerr, "%s is not valid JSON", path)
	}
	for _, c := range doc.Components {
		if c.UID == "net.minecraft" {
			minecraft = c.Version
		}
		for name, uid := range components() {
			if c.UID == uid {
				found = model.Loader{Name: name, Version: c.Version}
			}
		}
	}
	return minecraft, found, nil
}

// Instances implements launcher.Launcher.
func (p *Prism) Instances(ctx context.Context) ([]launcher.Instance, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := p.dataDir()
	if err != nil {
		return nil, err
	}
	if err := requireDataDir(data); err != nil {
		return nil, err
	}
	dir, err := p.instancesDir(data)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []launcher.Instance{}, nil
	}
	if err != nil {
		return nil, ioFail(err, "cannot read %s", dir)
	}
	out := make([]launcher.Instance, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		instDir := filepath.Join(dir, entry.Name())
		minecraft, loader, err := readVersions(instDir)
		if err != nil {
			return nil, err
		}
		out = append(out, launcher.Instance{
			Name: entry.Name(), Path: instanceGameDir(instDir), Minecraft: minecraft, Loader: loader.Name, LoaderVersion: loader.Version,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// writeJSONFile writes one mmc-pack.json document.
func writeJSONFile(path string, v packDocument) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return ioFail(err, "cannot encode %s", filepath.Base(path))
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return ioFail(err, "cannot write %s", path)
	}
	return nil
}

// newPackDocument builds the mmc-pack.json of a new instance: the two known
// components and nothing else.
func newPackDocument(minecraft, uid, version string) packDocument {
	return map[string]any{
		"formatVersion": 1,
		"components": []any{
			map[string]any{"uid": "net.minecraft", "version": minecraft, "important": true},
			map[string]any{"uid": uid, "version": version, "important": true},
		},
	}
}

// Create implements launcher.Launcher. It never reuses or overwrites an
// existing instance folder.
func (p *Prism) Create(ctx context.Context, s launcher.Spec) (launcher.Instance, error) {
	var none launcher.Instance
	if err := ctx.Err(); err != nil {
		return none, err
	}
	if err := launcher.CheckInstanceName(s.Name); err != nil {
		return none, err
	}
	if s.Minecraft == "" || s.LoaderVersion == "" {
		return none, fail(model.CodeUsage, "The pack needs a Minecraft and loader version", nil,
			"cannot create an instance without versions")
	}
	uid, err := loaderUID(s.Loader)
	if err != nil {
		return none, err
	}
	data, err := p.dataDir()
	if err != nil {
		return none, err
	}
	if err := requireDataDir(data); err != nil {
		return none, err
	}
	dir, err := p.instancesDir(data)
	if err != nil {
		return none, err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return none, ioFail(err, "cannot create %s", dir)
	}
	target := filepath.Join(dir, s.Name)
	exists := func() error {
		return fail(model.CodeConflict, "Choose another instance name", nil, "instance %s already exists in %s", s.Name, dir)
	}
	if _, err := os.Lstat(target); err == nil {
		return none, exists()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return none, ioFail(err, "cannot inspect %s", target)
	}
	if err := os.Mkdir(target, 0o750); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return none, exists()
		}
		return none, ioFail(err, "cannot create %s", target)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(target)
		}
	}()
	if err := writeJSONFile(filepath.Join(target, packName), newPackDocument(s.Minecraft, uid, s.LoaderVersion)); err != nil {
		return none, err
	}
	cfg := "InstanceType=OneSix\nname=" + s.Name + "\n"
	if err := os.WriteFile(filepath.Join(target, instanceCfg), []byte(cfg), 0o600); err != nil {
		return none, ioFail(err, "cannot write %s", filepath.Join(target, instanceCfg))
	}
	gameDir := filepath.Join(target, "minecraft")
	if err := os.Mkdir(gameDir, 0o750); err != nil {
		return none, ioFail(err, "cannot create %s", gameDir)
	}
	cleanup = false
	return launcher.Instance{Name: s.Name, Path: gameDir, Minecraft: s.Minecraft, Loader: s.Loader, LoaderVersion: s.LoaderVersion}, nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".mmc-pack-*.json")
	if err != nil {
		return ioFail(err, "cannot write %s", path)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return ioFail(err, "cannot write %s", path)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return ioFail(err, "cannot write %s", path)
	}
	if err := errors.Join(tmp.Sync(), tmp.Close()); err != nil {
		return ioFail(err, "cannot write %s", path)
	}
	if err := os.Rename(name, path); err != nil {
		return ioFail(err, "cannot write %s", path)
	}
	return nil
}

// instanceDir finds the folder of an existing instance.
func (p *Prism) instanceDir(name string) (string, error) {
	data, err := p.dataDir()
	if err != nil {
		return "", err
	}
	if err := requireDataDir(data); err != nil {
		return "", err
	}
	dir, err := p.instancesDir(data)
	if err != nil {
		return "", err
	}
	instDir := filepath.Join(dir, name)
	if info, err := os.Stat(instDir); errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return "", fail(model.CodeNotFound, "Run packdex launcher list prism", nil, "instance %s was not found in %s", name, dir)
	} else if err != nil {
		return "", ioFail(err, "cannot inspect %s", instDir)
	}
	return instDir, nil
}

// requireClosed refuses while the instance or Prism Launcher is running: Prism
// keeps instance settings in memory and writes them back.
func (p *Prism) requireClosed(i launcher.Instance) error {
	procs, err := p.processes()
	if err != nil {
		return nil //nolint:nilerr // this system cannot list processes
	}
	if launcher.JavaUsing(i.Path, procs) {
		return fail(model.CodeConflict, "Close the game and run packdex play again", nil, "instance %s is running", i.Name)
	}
	if launcher.AnyProcess(procs, isPrismProgram) {
		return fail(model.CodeConflict, "Quit Prism Launcher and run packdex play again", nil,
			"Prism Launcher is open, so it would overwrite changes to instance %s", i.Name)
	}
	return nil
}

// SetVersions implements launcher.Launcher. It refuses while the instance or
// Prism Launcher is running, since Prism keeps instance settings in memory.
func (p *Prism) SetVersions(ctx context.Context, i launcher.Instance, s launcher.Spec) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := launcher.CheckInstanceName(i.Name); err != nil {
		return err
	}
	if s.Minecraft == "" || s.LoaderVersion == "" {
		return fail(model.CodeUsage, "The pack needs a Minecraft and loader version", nil,
			"cannot set versions without a Minecraft and loader version")
	}
	loaderID, err := loaderUID(s.Loader)
	if err != nil {
		return err
	}
	instDir, err := p.instanceDir(i.Name)
	if err != nil {
		return err
	}
	if err := p.requireClosed(i); err != nil {
		return err
	}
	path := filepath.Join(instDir, packName)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fail(model.CodeNotFound, "Open the instance in Prism Launcher, or create it again", nil,
			"instance %s has no %s", i.Name, packName)
	}
	if err != nil {
		return ioFail(err, "cannot inspect %s", path)
	}
	if !info.Mode().IsRegular() {
		return fail(model.CodeUnsafePath, "Replace it with a normal file", nil, "%s is not a regular file", path)
	}
	raw, err := os.ReadFile(path) //nolint:gosec // the instance file just inspected
	if err != nil {
		return ioFail(err, "cannot read %s", path)
	}
	var doc packDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fail(model.CodeStateInvalid, "Fix the instance in Prism Launcher", err, "%s is not valid JSON", path)
	}
	if doc == nil {
		return fail(model.CodeStateInvalid, "Fix the instance in Prism Launcher", nil, "%s is not a JSON object", path)
	}
	list, _ := doc["components"].([]any)
	// Prism allows one loader. It adds the mappings that Fabric and Quilt need
	// again, for the right Minecraft version.
	list = slices.DeleteFunc(list, func(entry any) bool {
		comp, _ := entry.(map[string]any)
		uid, _ := comp["uid"].(string)
		return uid == "net.fabricmc.intermediary" || uid != loaderID && slices.Contains(slices.Collect(maps.Values(components())), uid)
	})
	foundMC, foundLoader := false, false
	for _, entry := range list {
		comp, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		uid, _ := comp["uid"].(string)
		switch uid {
		case "net.minecraft":
			comp["version"] = s.Minecraft
			foundMC = true
		case loaderID:
			comp["version"] = s.LoaderVersion
			foundLoader = true
		}
	}
	if !foundMC {
		list = append(list, map[string]any{"uid": "net.minecraft", "version": s.Minecraft, "important": true})
	}
	if !foundLoader {
		list = append(list, map[string]any{"uid": loaderID, "version": s.LoaderVersion, "important": true})
	}
	doc["components"] = list
	if _, ok := doc["formatVersion"]; !ok {
		doc["formatVersion"] = 1
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return ioFail(err, "cannot encode %s", path)
	}
	return writeAtomic(path, append(out, '\n'))
}

// Running implements launcher.Launcher. Prism has no command to ask whether an
// instance is running, so a Java process using its game folder is proof and
// anything else is unknown (SPEC section 4.4).
func (p *Prism) Running(ctx context.Context, i launcher.Instance) (launcher.RunState, error) {
	if err := ctx.Err(); err != nil {
		return launcher.RunningUnknown, err
	}
	procs, err := p.processes()
	if err != nil {
		return launcher.RunningUnknown, nil
	}
	if launcher.JavaUsing(i.Path, procs) {
		return launcher.RunningYes, nil
	}
	return launcher.RunningUnknown, nil
}

// Start implements launcher.Launcher.
func (p *Prism) Start(ctx context.Context, i launcher.Instance, j launcher.Join) error {
	if j.World != "" && j.Server != "" {
		return fail(model.CodeUsage, "Choose either --world or --server", nil, "cannot start with both a world and a server")
	}
	if err := launcher.CheckInstanceName(i.Name); err != nil {
		return err
	}
	args, err := launcher.Command(p.rt.Options, defaultProgram)
	if err != nil {
		return err
	}
	args = append(args, "--launch", i.Name)
	if j.World != "" {
		args = append(args, "--world", j.World)
	}
	if j.Server != "" {
		args = append(args, "--server", j.Server)
	}
	// Never add --offline or --username: Prism owns the account.
	return launcher.RunCommand(ctx, p.rt, args)
}

var _ launcher.Launcher = (*Prism)(nil)

func isPrismProgram(p launcher.Process) bool {
	return strings.Contains(launcher.ProcessBase(p), "prismlauncher")
}
