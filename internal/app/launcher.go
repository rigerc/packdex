package app

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/launcher/cmdlauncher"
	"github.com/rigerc/packdex/internal/launcher/pandora"
	"github.com/rigerc/packdex/internal/launcher/prism"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/resolve"
)

// Warning codes of launcher commands.
const (
	WarnLauncherRunningUnknown model.Code = "launcher_running_unknown"
)

// LauncherStreams is where a started launcher or game reads and writes.
type LauncherStreams struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

// LauncherInstance describes one instance found in a launcher.
type LauncherInstance struct {
	Name          string `json:"name"`
	Path          string `json:"path"`
	Minecraft     string `json:"minecraft"`
	Loader        string `json:"loader"`
	LoaderVersion string `json:"loader_version"`
	Linked        bool   `json:"linked,omitempty"`
}

// LauncherListRequest describes `launcher list`.
type LauncherListRequest struct {
	WorkDir string
	// Launcher is the launcher name. Empty uses the pack's linked launcher,
	// else prism.
	Launcher string
	Streams  LauncherStreams
	Environ  []string
}

// LauncherListResult lists the instances of one launcher.
type LauncherListResult struct {
	Launcher  string             `json:"launcher"`
	Instances []LauncherInstance `json:"instances"`
}

// LauncherLinkRequest describes `launcher link`.
type LauncherLinkRequest struct {
	WorkDir  string
	Launcher string
	Instance string
	Streams  LauncherStreams
	Environ  []string
}

// LauncherCreateRequest describes `launcher create`.
type LauncherCreateRequest struct {
	WorkDir  string
	Launcher string
	Instance string
	Streams  LauncherStreams
	Environ  []string
}

// LauncherLinkResult is the linked instance.
type LauncherLinkResult struct {
	Launcher      string `json:"launcher"`
	Instance      string `json:"instance"`
	Path          string `json:"path"`
	Minecraft     string `json:"minecraft"`
	Loader        string `json:"loader"`
	LoaderVersion string `json:"loader_version"`
	Managed       bool   `json:"managed"`
	// Java is only filled in by `launcher create`.
	Java *LauncherJava `json:"java_settings,omitempty"`
}

// PlayRequest describes `play`.
type PlayRequest struct {
	WorkDir string
	// Launcher is "" for the linked instance, else packdex's own launcher; or
	// "packdex" or the name of the linked launcher.
	Launcher string
	World    string
	Server   string
	Frozen   bool
	// The next four are only for packdex's own launcher.
	Player     string // the player's name for this run; "" is player_name
	AcceptEULA bool
	Prepare    bool // get everything to play without a network, and do not start
	Detach     bool // return once the game has started
	// Confirm asks the user to accept the EULA; nil when nobody can be asked.
	Confirm func(ctx context.Context, url string) (bool, error)
	// IgnoreMissingMods starts the game although a jar needs a mod that the
	// pack lacks; the game will most likely stop at its own error screen.
	IgnoreMissingMods bool
	// Streams are given to the launcher program. With --json, Stdout should be
	// stderr so stdout carries only the result.
	Streams LauncherStreams
	// Environ is the environment for what play starts, without packdex's
	// credentials; nil is that of this process.
	Environ  []string
	Progress Progress
}

// PlayResult says what `play` installed and started.
type PlayResult struct {
	Launcher      string          `json:"launcher"`
	Instance      string          `json:"instance"`
	Path          string          `json:"path"`
	Minecraft     string          `json:"minecraft"`
	Loader        string          `json:"loader"`
	LoaderVersion string          `json:"loader_version"`
	Managed       bool            `json:"managed"`
	Updated       bool            `json:"updated"`
	Java          LauncherJava    `json:"java_settings"`
	Changed       bool            `json:"changed"`
	Actions       []InstallAction `json:"actions"`
	Started       bool            `json:"started"`
	// Game is set when packdex's own launcher started the game.
	Game *PlayGame `json:"game,omitempty"`
}

// launcherRegistry returns the adapters this build supports. Tests replace it
// to use a fake launcher.
func (d *Deps) launcherRegistry() *launcher.Registry {
	if d.launchers != nil {
		return d.launchers
	}
	reg := launcher.NewRegistry()
	reg.Register(model.LauncherPrism, func(rt launcher.Runtime) launcher.Launcher { return prism.New(rt) })
	reg.Register(model.LauncherPandora, func(rt launcher.Runtime) launcher.Launcher { return pandora.New(rt) })
	reg.Register(model.LauncherCmdLauncher, func(rt launcher.Runtime) launcher.Launcher { return cmdlauncher.New(rt) })
	return reg
}

func (d *Deps) openLauncher(name model.LauncherName, streams LauncherStreams, environ []string) (launcher.Launcher, error) {
	factory, ok := d.launcherRegistry().Lookup(name)
	if !ok {
		return nil, usage("launcher "+string(name)+" is not available in this build",
			"Use a launcher this build supports, or update packdex")
	}
	if environ == nil {
		environ = os.Environ()
	}
	lc := d.Config.Launchers[string(name)]
	return factory(launcher.Runtime{
		Options: launcher.Options{Command: slices.Clone(lc.Command), Dir: lc.Dir},
		Environ: launcher.CleanEnv(environ), Stdin: streams.Stdin, Stdout: streams.Stdout, Stderr: streams.Stderr,
	}), nil
}

// packLocal finds the pack around workDir and reads its local.toml.
func (d *Deps) packLocal(workDir string) (string, install.Local, error) {
	packDir, err := d.findPack(workDir)
	if err != nil {
		return "", install.Local{}, err
	}
	local, err := install.ReadLocal(packDir)
	if err != nil {
		return "", install.Local{}, err
	}
	return packDir, local, nil
}

// LauncherLinked reports whether the pack has a linked launcher instance.
func (d *Deps) LauncherLinked(workDir string) (bool, error) {
	_, local, err := d.packLocal(workDir)
	return local.Launcher != nil, err
}

func parseLauncherName(raw string) (model.LauncherName, error) {
	if raw == "" {
		return "", usage("a launcher name is needed", "Use prism")
	}
	return launcher.ParseName(raw)
}

func findInstance(instances []launcher.Instance, name string) (launcher.Instance, bool) {
	for _, inst := range instances {
		if inst.Name == name {
			return inst, true
		}
	}
	return launcher.Instance{}, false
}

// LauncherList lists the instances of a launcher (SPEC section 4.4).
func (d *Deps) LauncherList(ctx context.Context, q LauncherListRequest) (LauncherListResult, error) {
	res := LauncherListResult{Launcher: "", Instances: []LauncherInstance{}}
	linkedLauncher, linkedInstance := "", ""
	if packDir, err := d.findIfClear(q.WorkDir); err == nil {
		local, err := install.ReadLocal(packDir)
		if err != nil {
			return res, err
		}
		if local.Launcher != nil {
			linkedLauncher, linkedInstance = local.Launcher.Name, local.Launcher.Instance
		}
	} else if model.CodeOf(err) != model.CodePackNotFound {
		return res, err
	}
	name := q.Launcher
	if name == "" {
		name = linkedLauncher
	}
	if name == "" {
		name = string(model.LauncherPrism)
	}
	parsed, err := parseLauncherName(name)
	if err != nil {
		return res, err
	}
	adapter, err := d.openLauncher(parsed, q.Streams, q.Environ)
	if err != nil {
		return res, err
	}
	instances, err := adapter.Instances(ctx)
	if err != nil {
		return res, err
	}
	res.Launcher = string(parsed)
	for _, inst := range instances {
		res.Instances = append(res.Instances, LauncherInstance{
			Name: inst.Name, Path: inst.Path, Minecraft: inst.Minecraft, Loader: inst.Loader, LoaderVersion: inst.LoaderVersion,
			Linked: string(parsed) == linkedLauncher && inst.Name == linkedInstance,
		})
	}
	return res, nil
}

// LauncherLink links an existing launcher instance to the pack (SPEC section
// 4.4 and section 7.1).
func (d *Deps) LauncherLink(ctx context.Context, q LauncherLinkRequest) (LauncherLinkResult, []model.Warning, error) {
	var res LauncherLinkResult
	packDir, local, err := d.packLocal(q.WorkDir)
	if err != nil {
		return res, nil, err
	}
	parsed, err := parseLauncherName(q.Launcher)
	if err != nil {
		return res, nil, err
	}
	if err := launcher.CheckInstanceName(q.Instance); err != nil {
		return res, nil, err
	}
	adapter, err := d.openLauncher(parsed, q.Streams, q.Environ)
	if err != nil {
		return res, nil, err
	}
	instances, err := adapter.Instances(ctx)
	if err != nil {
		return res, nil, err
	}
	inst, ok := findInstance(instances, q.Instance)
	if !ok {
		return res, nil, &model.Error{
			Code: model.CodeNotFound, Message: fmt.Sprintf("instance %q was not found in %s", q.Instance, parsed),
			Hint: "Run packdex launcher list " + string(parsed), Entries: nil, Err: nil,
		}
	}
	link := install.Launcher{Name: string(parsed), Instance: inst.Name, Managed: false, Estimated: false, Java: nil}
	if old := local.Launcher; old != nil && old.Name == link.Name && old.Instance == link.Instance {
		link = *old // the same instance keeps its record
	}
	local.Launcher = &link
	if err := install.WriteLocal(packDir, local); err != nil {
		return res, nil, err
	}
	res = LauncherLinkResult{
		Launcher: string(parsed), Instance: inst.Name, Path: inst.Path,
		Minecraft: inst.Minecraft, Loader: inst.Loader, LoaderVersion: inst.LoaderVersion, Managed: link.Managed, Java: nil,
	}
	return res, linkJava(ctx, adapter, inst, packDir, local), nil
}

// LauncherCreate creates an instance with the pack's versions and links it
// (SPEC section 4.4). It never overwrites an existing instance.
func (d *Deps) LauncherCreate(ctx context.Context, q LauncherCreateRequest) (LauncherLinkResult, []model.Warning, error) {
	var res LauncherLinkResult
	packDir, local, err := d.packLocal(q.WorkDir)
	if err != nil {
		return res, nil, err
	}
	p, err := OpenPack(packDir)
	if err != nil {
		return res, nil, err
	}
	java, err := mergeJava(p.Manifest, local, model.SideClient)
	if err != nil {
		return res, nil, err
	}
	parsed, err := parseLauncherName(q.Launcher)
	if err != nil {
		return res, nil, err
	}
	if err := launcher.CheckInstanceName(q.Instance); err != nil {
		return res, nil, err
	}
	adapter, err := d.openLauncher(parsed, q.Streams, q.Environ)
	if err != nil {
		return res, nil, err
	}
	inst, err := adapter.Create(ctx, launcher.Spec{
		Name: q.Instance, Minecraft: p.Manifest.Minecraft, Loader: p.Manifest.Loader.Name, LoaderVersion: p.Manifest.Loader.Version,
	})
	if err != nil {
		return res, nil, err
	}
	local.Launcher = &install.Launcher{Name: string(parsed), Instance: inst.Name, Managed: true, Estimated: false, Java: nil}
	if err := install.WriteLocal(packDir, local); err != nil {
		return res, nil, err
	}
	estimate, warnings := 0, []model.Warning(nil)
	if java.Memory == 0 {
		estimate, warnings = d.createMemory(p, java.MinMemory)
	}
	applied, found, err := applyJava(ctx, adapter, inst, packDir, local, java, estimate)
	warnings = append(warnings, found...)
	if err != nil {
		return res, warnings, err
	}
	res = LauncherLinkResult{
		Launcher: string(parsed), Instance: inst.Name, Path: inst.Path,
		Minecraft: p.Manifest.Minecraft, Loader: p.Manifest.Loader.Name, LoaderVersion: p.Manifest.Loader.Version, Managed: true, Java: &applied,
	}
	return res, warnings, nil
}

// Play installs the client side and starts the game: in the linked launcher's
// instance, or with packdex's own launcher (SPEC section 4.4).
func (d *Deps) Play(ctx context.Context, q PlayRequest) (PlayResult, []model.Warning, error) {
	var res PlayResult
	if q.World != "" && q.Server != "" {
		return res, nil, usage("--world and --server cannot be used together", "Choose one of them")
	}
	// An empty environment has no display, so the game could not open a window.
	if q.Environ == nil {
		q.Environ = os.Environ()
	}
	packDir, local, err := d.packLocal(q.WorkDir)
	if err != nil {
		return res, nil, err
	}
	own, err := ownPlay(q, local)
	if err != nil {
		return res, nil, err
	}
	if own {
		return d.playOwn(ctx, q, packDir, local)
	}
	parsed, err := parseLauncherName(local.Launcher.Name)
	if err != nil {
		return res, nil, err
	}
	adapter, err := d.openLauncher(parsed, q.Streams, q.Environ)
	if err != nil {
		return res, nil, err
	}
	instances, err := adapter.Instances(ctx)
	if err != nil {
		return res, nil, err
	}
	inst, ok := findInstance(instances, local.Launcher.Instance)
	if !ok {
		return res, nil, &model.Error{
			Code: model.CodeNotFound, Message: fmt.Sprintf("linked instance %q was not found in %s", local.Launcher.Instance, parsed),
			Hint: "Run packdex launcher list " + string(parsed), Entries: nil, Err: nil,
		}
	}
	res = PlayResult{
		Launcher: string(parsed), Instance: inst.Name, Path: inst.Path,
		Minecraft: inst.Minecraft, Loader: inst.Loader, LoaderVersion: inst.LoaderVersion,
		Managed: local.Launcher.Managed, Updated: false,
		Java: newLauncherJava(model.JavaSettings{Memory: 0, MinMemory: 0, Flags: nil}, false, nil), Changed: false, Actions: []InstallAction{}, Started: false,
		Game: nil,
	}
	var warnings []model.Warning

	// 2. Refuse a running instance; warn when the launcher cannot tell.
	state, rerr := adapter.Running(ctx, inst)
	if ctx.Err() != nil {
		return res, warnings, ctx.Err()
	}
	switch {
	case rerr != nil || state == launcher.RunningUnknown:
		warnings = append(warnings, model.Warning{
			Code:    WarnLauncherRunningUnknown,
			Message: fmt.Sprintf("cannot tell whether instance %s is running; continuing", inst.Name), Entries: nil,
		})
	case state == launcher.RunningYes:
		return res, warnings, &model.Error{
			Code: model.CodeConflict, Message: fmt.Sprintf("instance %s is running", inst.Name),
			Hint: "Close the game and run packdex play again", Entries: nil, Err: nil,
		}
	}

	// 3. Compare versions with the pack. A stale lock is updated by install
	// below, so the manifest gives the versions the pack will need.
	p, err := OpenPack(packDir)
	if err != nil {
		return res, warnings, err
	}
	if q.Frozen {
		if err := p.CheckLock(); err != nil {
			return res, warnings, err
		}
	}
	java, err := mergeJava(p.Manifest, local, model.SideClient)
	if err != nil {
		return res, warnings, err
	}
	wantMC, wantLoader := p.Manifest.Minecraft, p.Manifest.Loader.Version
	res.Minecraft, res.Loader, res.LoaderVersion = wantMC, p.Manifest.Loader.Name, wantLoader
	// A launcher need not tell the loader; its version must be right anyway.
	otherLoader := inst.Loader != "" && inst.Loader != p.Manifest.Loader.Name
	if inst.Minecraft != wantMC || inst.LoaderVersion != wantLoader || otherLoader {
		if !local.Launcher.Managed {
			display := loader.Display(p.Manifest.Loader.Name)
			return res, warnings, &model.Error{
				Code: model.CodeConflict,
				Message: fmt.Sprintf("instance %s uses Minecraft %s and %s %s, but the pack needs Minecraft %s and %s %s",
					inst.Name, describeVersion(inst.Minecraft), loader.Display(cmp.Or(inst.Loader, p.Manifest.Loader.Name)), describeVersion(inst.LoaderVersion), wantMC, display, wantLoader),
				Hint: "Change the instance's versions in " + string(parsed) + ", or create one with packdex launcher create " +
					string(parsed) + " <instance>", Entries: nil, Err: nil,
			}
		}
		if err := adapter.SetVersions(ctx, inst, launcher.Spec{Name: inst.Name, Minecraft: wantMC, Loader: p.Manifest.Loader.Name, LoaderVersion: wantLoader}); err != nil {
			return res, warnings, err
		}
		res.Updated = true
	}
	// The Java settings are policy, not part of the lock, so --frozen has no say.
	applied, jwarnings, err := applyJava(ctx, adapter, inst, packDir, local, java, 0)
	warnings = append(warnings, jwarnings...)
	if err != nil {
		return res, warnings, err
	}
	res.Java = applied

	// 4. Install as in section 4.3, with the instance's game folder as target.
	installed, iwarnings, err := d.install(ctx, InstallRequest{
		WorkDir: packDir, Source: "", To: inst.Path, Ref: "", Side: model.SideClient,
		Frozen: q.Frozen, Overwrite: false, Force: false, DryRun: false, Progress: q.Progress,
	}, installHold{lock: nil, forget: true})
	warnings = append(warnings, iwarnings...)
	if err != nil {
		return res, warnings, err
	}
	res.Changed, res.Actions = installed.Changed, installed.Actions
	if res.Actions == nil {
		res.Actions = []InstallAction{}
	}

	// 5. Stop when a jar needs a mod that the pack lacks: the game would only
	// show its "missing or unsupported mods" screen.
	missing, err := playMissingMods(packDir)
	if err != nil {
		return res, warnings, err
	}
	if len(missing) > 0 {
		if !q.IgnoreMissingMods {
			return res, warnings, missingModsError(missing)
		}
		warnings = append(warnings, modWarnings(missing)...)
	}

	// The memory of an estimate is the user's to change, so this only warns.
	warnings = append(warnings, d.playMemory(ctx, adapter, inst, packDir)...)
	if err := ctx.Err(); err != nil {
		return res, warnings, err
	}

	// 6. Start.
	if err := adapter.Start(ctx, inst, launcher.Join{World: q.World, Server: q.Server}); err != nil {
		return res, warnings, err
	}
	res.Started = true
	return res, warnings, nil
}

// playMissingMods lists what the client would stop at, from the lock as the
// install left it.
func playMissingMods(packDir string) ([]resolve.ModProblem, error) {
	p, err := OpenPack(packDir)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(resolve.CheckMods(p.Lock, p.Manifest, shipsJars(packDir)), func(x resolve.ModProblem) bool {
		return x.Side != model.SideBoth && x.Side != model.SideClient
	}), nil
}

func missingModsError(problems []resolve.ModProblem) error {
	keys := make([]string, 0, len(problems))
	lines := make([]string, 0, len(problems))
	for _, p := range problems {
		keys = append(keys, p.Key)
		lines = append(lines, p.String())
	}
	slices.Sort(keys)
	return &model.Error{
		Code:    model.CodeConflict,
		Message: "the game would not start: " + strings.Join(lines, "; "),
		Hint:    "Run packdex add --missing to look for the mods, or --ignore-missing-mods to start anyway",
		Entries: slices.Compact(keys), Err: nil,
	}
}

func describeVersion(v string) string {
	if v == "" {
		return "(unknown)"
	}
	return v
}
