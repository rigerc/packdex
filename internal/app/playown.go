package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rigerc/packdex/internal/game"
	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/server"
)

// stopGrace is how long a game may take to close after Ctrl+C.
const stopGrace = 10 * time.Second

// PlayGame is what became of the game that packdex's own launcher started.
type PlayGame struct {
	Player string `json:"player"`
	Log    string `json:"log"`
	PID    int    `json:"pid"`
	// ExitCode and Stopped are set when packdex waited for the game.
	ExitCode *int  `json:"exit_code,omitempty"`
	Stopped  *bool `json:"stopped,omitempty"`
	// CrashReport is the absolute path of the report that the game wrote.
	CrashReport string   `json:"crash_report,omitempty"`
	Reasons     []string `json:"reasons,omitempty"`
}

// ownPlay reports whether q plays with packdex's own launcher.
func ownPlay(q PlayRequest, local install.Local) (bool, error) {
	linkedName := ""
	if local.Launcher != nil {
		linkedName = local.Launcher.Name
	}
	switch name := cmp.Or(q.Launcher, linkedName, string(model.LauncherPackdex)); {
	case name == string(model.LauncherPackdex):
		return true, nil
	case name != linkedName:
		return false, usage("this pack is not linked to the launcher "+strconv.Quote(oneLine(name)),
			"Run packdex launcher link <launcher> <instance> first, or give --launcher "+string(model.LauncherPackdex))
	}
	var flags []string
	for _, f := range []struct {
		name  string
		given bool
	}{{"--prepare", q.Prepare}, {"--detach", q.Detach}, {"--player", q.Player != ""}, {"--accept-eula", q.AcceptEULA}} {
		if f.given {
			flags = append(flags, f.name)
		}
	}
	if len(flags) > 0 {
		return false, usage(strings.Join(flags, ", ")+" only work with packdex's own launcher",
			"Drop them, or give --launcher "+string(model.LauncherPackdex))
	}
	return false, nil
}

// OwnLauncherSupports reports whether packdex's own launcher can start the pack
// around workDir on this computer.
func (d *Deps) OwnLauncherSupports(workDir string) (bool, error) {
	packDir, err := d.findPack(workDir)
	if err != nil {
		return false, err
	}
	p, err := OpenPack(packDir)
	if err != nil {
		return false, err
	}
	_, err = d.gameSystem(p.Manifest.Loader.Name)
	return err == nil, nil
}

// gameSystem is the system the game would run on, when packdex can start a pack
// of this loader there.
func (d *Deps) gameSystem(loaderName string) (game.System, error) {
	if _, err := loader.ClientSide(loaderName); err != nil {
		return game.System{OS: "", Arch: ""}, err
	}
	system, ok := game.SystemOf(d.gameOS, d.gameArch)
	if !ok {
		return system, usage(fmt.Sprintf("packdex's own launcher cannot start the game on %s/%s yet", d.gameOS, d.gameArch),
			"Link the pack to a launcher with `packdex launcher link`")
	}
	return system, nil
}

// ownRun is what the checks before an own play found out.
type ownRun struct {
	pack   *Pack
	system game.System
	player game.Player // zero with --prepare
	target string      // the game folder of the pack
	res    PlayResult
}

// checkOwn is everything that can fail before anything is downloaded or changed.
func (d *Deps) checkOwn(ctx context.Context, q PlayRequest, packDir string, local install.Local) (ownRun, error) {
	var run ownRun
	p, err := OpenPack(packDir)
	if err != nil {
		return run, err
	}
	run.pack = p
	if run.system, err = d.gameSystem(p.Manifest.Loader.Name); err != nil {
		return run, err
	}
	if !q.Prepare {
		name := cmp.Or(q.Player, d.Config.PlayerName)
		if name == "" {
			return run, usage("the player has no name",
				"Run packdex config set player_name <name>, or give --player")
		}
		if run.player, err = game.OfflinePlayer(name); err != nil {
			return run, err
		}
	}
	if d.GameDir == "" {
		return run, &model.Error{
			Code: model.CodeInternal, Message: "cannot find a folder for the game",
			Hint: "Set HOME, or XDG_DATA_HOME to an absolute path", Entries: nil, Err: nil,
		}
	}
	// Settings that do not fit together stop play before any change.
	if _, err := mergeJava(p.Manifest, local, model.SideClient); err != nil {
		return run, err
	}
	target, err := install.SelectTarget(install.TargetQuery{
		Side: model.SideClient, To: "", PackDir: packDir, Local: local, WorkDir: q.WorkDir, Resolver: nil,
	})
	if err != nil {
		return run, err
	}
	run.target = target.Dir
	status, err := game.StatusOf(run.target)
	if err != nil {
		return run, err
	}
	if status.Running {
		return run, &model.Error{
			Code: model.CodeConflict, Message: "the game already runs in " + run.target,
			Hint: "Close the game, or wait for it to end", Entries: nil, Err: nil,
		}
	}
	if q.Frozen {
		if err := p.CheckLock(); err != nil {
			return run, err
		}
	}
	// Asked last, so that a yes is never followed by a failure of these checks.
	accepted, err := d.eulaForGame(ctx, q)
	if err != nil {
		return run, err
	}
	if accepted {
		if err := rememberEULA(d.GameDir); err != nil {
			return run, err
		}
	}
	run.res = PlayResult{
		Launcher: string(model.LauncherPackdex), Instance: "", Path: run.target,
		Minecraft: p.Manifest.Minecraft, Loader: p.Manifest.Loader.Name, LoaderVersion: p.Manifest.Loader.Version,
		Managed: true, Updated: false,
		Java: newLauncherJava(model.JavaSettings{Memory: 0, MinMemory: 0, Flags: nil}, false, nil), Changed: false,
		Actions: []InstallAction{}, Started: false, Game: nil,
	}
	return run, nil
}

// eulaForGame fails unless the user has accepted Minecraft's EULA: with the
// flag, their config, an earlier yes, or when asked. fresh is true for a yes
// that is not remembered yet. Only the shared game folder remembers it, so that
// a pack cannot accept it.
func (d *Deps) eulaForGame(ctx context.Context, q PlayRequest) (fresh bool, err error) {
	if q.AcceptEULA {
		return true, nil
	}
	if d.Config.AcceptEULA {
		return false, nil
	}
	if ok, err := server.EULAAccepted(d.GameDir); ok || err != nil {
		return false, err
	}
	if q.Confirm != nil {
		ok, err := q.Confirm(ctx, server.EULAURL)
		if ok || err != nil {
			return ok, err
		}
	}
	return false, &model.Error{
		Code: model.CodeEULA, Message: "Minecraft's EULA is not accepted: " + server.EULAURL,
		Hint: "Give --accept-eula, or run packdex config set accept_eula true", Entries: nil, Err: nil,
	}
}

func rememberEULA(dir string) error {
	if ok, err := server.EULAAccepted(dir); ok && err == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return ioError("cannot create "+dir, err)
	}
	return server.AcceptEULA(dir)
}

// playOwn installs the client side and starts it with packdex's own launcher.
func (d *Deps) playOwn(ctx context.Context, q PlayRequest, packDir string, local install.Local) (PlayResult, []model.Warning, error) {
	run, err := d.checkOwn(ctx, q, packDir, local)
	if err != nil {
		return PlayResult{}, nil, err
	}
	res := run.res
	// Held until the game has started, whose record then keeps installs out: its
	// mods must not change in between.
	held, err := install.Acquire(run.target)
	if err != nil {
		return res, nil, err
	}
	defer func() { _ = held.Close() }()
	installed, warnings, err := d.install(ctx, InstallRequest{
		WorkDir: packDir, Source: "", To: "", Ref: "", Side: model.SideClient,
		Frozen: q.Frozen, Overwrite: false, Force: false, DryRun: false, Progress: q.Progress,
	}, installHold{lock: held, forget: true})
	if err != nil {
		return res, warnings, err
	}
	res.Changed = installed.Changed
	if installed.Actions != nil {
		res.Actions = installed.Actions
	}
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

	version, chosen, found, err := d.prepareGame(ctx, q, run)
	warnings = append(warnings, found...)
	if err != nil {
		return res, warnings, err
	}

	// The install can have changed the lock.
	p, err := OpenPack(packDir)
	if err != nil {
		return res, warnings, err
	}
	settings, err := mergeJava(p.Manifest, local, model.SideClient)
	if err != nil {
		return res, warnings, err
	}
	res.Java = newLauncherJava(settings, false, nil)
	if settings.Memory == 0 {
		need, err := d.memoryNeed(p, model.SideClient)
		if err != nil {
			return res, warnings, err
		}
		settings.Memory = need.atLeast(settings.MinMemory)
		res.Java = newLauncherJava(settings, false, nil)
		res.Java.Estimated = true
		warnings = append(warnings, need.warnings()...)
	}
	if q.Prepare {
		return res, warnings, ctx.Err()
	}

	command, err := game.Build(game.LaunchQuery{
		Version: version, Player: run.player, Java: chosen, Settings: settings, Dir: run.target,
		Join: game.Join{World: q.World, Server: q.Server}, System: run.system,
		Environ: server.ChildEnv(q.Environ), LauncherVersion: d.Version,
	})
	if err != nil {
		return res, warnings, err
	}
	running, err := game.Start(ctx, command)
	if err != nil {
		return res, warnings, err
	}
	log := game.LogPath(run.target)
	res.Started = true
	res.Game = &PlayGame{
		Player: run.player.Name, Log: log, PID: running.PID(), ExitCode: nil, Stopped: nil, CrashReport: "", Reasons: nil,
	}
	q.Progress.say(StageLaunch, "starting Minecraft %s as %s; its output goes to %s", res.Minecraft, run.player.Name, log)
	if q.Detach {
		return res, warnings, nil
	}
	_ = held.Close() // the game can run for hours
	err = waitGame(ctx, running, run.target, res.Game)
	return res, warnings, err
}

// waitGame waits for the game to end and fills in out. When ctx ends first it
// closes the game, which is no failure.
func waitGame(ctx context.Context, running *game.Game, dir string, out *PlayGame) error {
	result, err := running.Wait(ctx)
	if err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		if err := running.Stop(stopGrace); err != nil {
			return err
		}
		result, err = running.Wait(context.WithoutCancel(ctx))
	}
	if err != nil {
		return err
	}
	out.ExitCode, out.Stopped = &result.ExitCode, &result.Stopped
	if result.CrashReport != "" {
		out.CrashReport = oneLine(filepath.Join(dir, filepath.FromSlash(result.CrashReport)))
	}
	for _, reason := range result.Reasons {
		out.Reasons = append(out.Reasons, oneLine(reason))
	}
	if result.Stopped || result.ExitCode == 0 && result.CrashReport == "" {
		return nil
	}
	return gameFailed(result, out)
}

// gameFailed explains a game that ended badly by itself.
func gameFailed(result game.Result, out *PlayGame) error {
	message := "the game ended with exit code " + strconv.Itoa(result.ExitCode)
	if out.CrashReport != "" {
		message = "the game crashed\ncrash report: " + out.CrashReport
	}
	message += "\nlog: " + out.Log
	if len(result.Tail) > 0 {
		message += "\nlast lines:"
		for _, line := range result.Tail {
			message += "\n  " + oneLine(line)
		}
	}
	return &model.Error{
		Code: model.CodeGameFailed, Message: message, Hint: "See the log for what went wrong",
		Entries: slices.Clone(out.Reasons), Err: nil,
	}
}

// prepareGame gets the game, its loader and Java. Once a version is prepared, it
// makes no request.
func (d *Deps) prepareGame(ctx context.Context, q PlayRequest, run ownRun) (game.Version, java.Java, []model.Warning, error) {
	var warnings []model.Warning
	m := run.pack.Manifest
	report := &gameReporter{
		progress: q.Progress, inner: serverSource{d.files}, mu: sync.Mutex{}, said: "",
		state:     game.PrepareProgress{Stage: "", Done: 0, Total: 0, Bytes: 0, TotalBytes: 0},
		minecraft: m.Minecraft, loader: loader.Display(m.Loader.Name) + " " + m.Loader.Version,
	}
	findJava := func(ctx context.Context, major int) (java.Java, error) {
		found, more, err := d.findJava(ctx, java.Query{Major: major, Paths: d.Config.JavaPaths})
		if err == nil && found.Major == major {
			warnings = append(warnings, more...)
			return found, nil
		}
		if err != nil && model.CodeOf(err) != model.CodeJavaMissing {
			return java.Java{}, err
		}
		_, exactErr := exactJava(major, found, err)
		if exactErr == nil {
			return found, nil
		}
		managed, ensureErr := java.Ensure(ctx, java.EnsureQuery{
			Major: major, Dir: filepath.Join(d.GameDir, "java"), OS: d.gameOS, Arch: d.gameArch,
			Fetcher: serverSource{d.files}, Progress: report.javaProgress,
		})
		if ensureErr == nil {
			return managed, nil
		}
		if model.CodeOf(ensureErr) == model.CodeNetwork {
			return java.Java{}, ensureErr
		}
		var platform *model.Error
		if errors.As(ensureErr, &platform) && platform.Code == model.CodePlatform {
			// Adoptium does not offer this Java here: say that it is missing, as
			// before, and why the download did not happen.
			var missing *model.Error
			if errors.As(exactErr, &missing) {
				kept := *missing
				kept.Hint = kept.Hint + "\n" + platform.Message
				kept.Err = exactErr
				return java.Java{}, &kept
			}
		}
		return java.Java{}, ensureErr
	}
	version, chosen, err := game.Prepare(ctx, game.PrepareQuery{
		Dir: d.GameDir, CacheDir: d.cacheDir, Minecraft: m.Minecraft, Loader: m.Loader.Name, LoaderVersion: m.Loader.Version,
		Source: report, Java: findJava, Env: server.ChildEnv(q.Environ), Log: nil, System: run.system,
		Concurrency: d.Config.Concurrency, Progress: report.report, Offline: false,
	})
	// The hint of a Java that was not found already says why its paths failed.
	if err != nil && model.CodeOf(err) == model.CodeJavaMissing {
		warnings = nil
	}
	return version, chosen, warnings, err
}

// exactJava refuses any other Java than the one asked for, also a newer one: mods
// break on it.
func exactJava(major int, found java.Java, err error) (java.Java, error) {
	none := java.Java{Path: "", Major: 0, Version: ""}
	if err != nil && model.CodeOf(err) != model.CodeJavaMissing {
		return none, err
	}
	if err == nil && found.Major == major {
		return found, nil
	}
	have := "no Java " + strconv.Itoa(major) + " was found"
	if err == nil {
		have = "only Java " + found.Version + " was found"
	}
	return none, &model.Error{
		Code:    model.CodeJavaMissing,
		Message: fmt.Sprintf("this version of Minecraft needs Java %d, but %s", major, have),
		Hint:    fmt.Sprintf("Install Java %d, or add the path of its java program to java_paths in config.toml", major),
		Entries: nil, Err: err,
	}
}

// gameReporter passes on the progress of Prepare, and says what a stage gets
// when the first request of it shows that something is missing.
type gameReporter struct {
	progress          Progress
	inner             serverSource
	minecraft, loader string

	mu    sync.Mutex // guards the fields below and the calls of progress
	state game.PrepareProgress
	said  game.PrepareStage
}

func (r *gameReporter) Get(ctx context.Context, url string, limit int64) ([]byte, error) {
	r.fetching()
	return r.inner.Get(ctx, url, limit)
}

func (r *gameReporter) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	r.fetching()
	return r.inner.Open(ctx, url)
}

func (r *gameReporter) report(p game.PrepareProgress) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state = p
	if p.Stage == game.PrepareWait {
		r.progress.say(StageGame, "waiting for another pack that is being prepared")
	}
	if r.progress != nil && p.Total > 0 {
		r.progress(Event{Stage: StageGame, Message: "", Done: p.Done, Total: p.Total, Bytes: p.Bytes, TotalBytes: p.TotalBytes})
	}
}

// fetching says once for each stage what it gets.
func (r *gameReporter) fetching() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.said == r.state.Stage {
		return
	}
	r.said = r.state.Stage
	size := fmt.Sprintf("(%s files, %d MB)", thousands(r.state.Total), (r.state.TotalBytes+500_000)/1_000_000)
	switch r.state.Stage {
	case game.PrepareData:
		r.progress.say(StageGame, "reading Mojang's data for Minecraft %s", r.minecraft)
	case game.PrepareLibraries:
		r.progress.say(StageGame, "getting Minecraft %s %s", r.minecraft, size)
	case game.PrepareAssets:
		r.progress.say(StageGame, "getting the sounds and textures of Minecraft %s %s", r.minecraft, size)
	case game.PrepareLoader:
		r.progress.say(StageGame, "installing %s", r.loader)
	case game.PrepareJava, game.PrepareWait:
	}
}

// javaProgress passes the progress of downloading Java to the command's
// progress. A new download starts its own batch of bytes.
func (r *gameReporter) javaProgress(p java.EnsureProgress) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p.Message != "" {
		r.progress.say(StageGame, "%s", p.Message)
		return
	}
	if r.progress != nil && (p.TotalBytes > 0 || p.Done > 0) {
		r.progress(Event{Stage: StageGame, Message: "", Done: p.Done, Total: p.Total, Bytes: p.Bytes, TotalBytes: p.TotalBytes})
	}
}

// thousands writes a count with commas, as 3,890.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
