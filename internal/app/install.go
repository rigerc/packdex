package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/rigerc/packdex/internal/game"
	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/pkgio"
	"github.com/rigerc/packdex/internal/resolve"
)

// Warning codes of install.
const (
	WarnLoaderMismatch model.Code = "loader_mismatch"
	WarnFallback       model.Code = "download_fallback"
)

// InstallRequest describes one install or update.
type InstallRequest struct {
	WorkDir   string
	Source    string // Git URL, pack folder or packdex archive; "" is the pack or the recorded origin
	To        string
	Ref       string
	Side      model.Side // "" is the side already installed in the target, else client
	Frozen    bool
	Overwrite bool
	Force     bool // accept unmet requirements and incompatibilities when resolving
	DryRun    bool
	Progress  Progress
}

// InstallAction is one change to the game folder.
type InstallAction struct {
	Op    install.Op `json:"op"`
	Path  string     `json:"path"`
	Entry string     `json:"entry,omitempty"`
}

// InstallResult says what was, or with DryRun would be, done.
type InstallResult struct {
	Target      string          `json:"target"`
	Side        model.Side      `json:"side"`
	Source      string          `json:"source"` // git, folder or archive
	Commit      string          `json:"commit,omitempty"`
	DryRun      bool            `json:"dry_run"`
	Changed     bool            `json:"changed"`
	Recovered   bool            `json:"recovered,omitempty"`
	Interrupted bool            `json:"interrupted,omitempty"`
	Actions     []InstallAction `json:"actions"`
}

// packSource is where the pack of an install comes from.
type packSource struct {
	dir      string // local or folder pack; "" for the others
	local    bool   // the pack the user is working in
	url, ref string // Git
	archive  string // packdex archive
}

// Install brings a game folder up to date with a pack (PLAN "Installing and
// updating servers"). Only the pack the user is working in is re-resolved; a
// Git, folder or archive source is installed exactly as locked.
func (d *Deps) Install(ctx context.Context, q InstallRequest) (InstallResult, []model.Warning, error) {
	return d.install(ctx, q, installHold{lock: nil, forget: false})
}

// installHold is what `run server` and `play` change about an install.
type installHold struct {
	lock   *install.Lock // already held on the target of a local pack
	forget bool          // do not remember --to in local.toml
}

func (d *Deps) install(ctx context.Context, q InstallRequest, hold installHold) (InstallResult, []model.Warning, error) {
	res := InstallResult{
		Target: "", Side: q.Side, Source: "", Commit: "", DryRun: q.DryRun, Changed: false,
		Recovered: false, Interrupted: false, Actions: []InstallAction{},
	}
	if q.Side != "" && q.Side != model.SideClient && q.Side != model.SideServer {
		return res, nil, usage("--side must be client or server", "")
	}
	if q.To != "" {
		q.To = absFrom(q.WorkDir, q.To)
	}
	src, err := d.findSource(q)
	if err != nil {
		return res, nil, err
	}
	if res.Side == "" {
		res.Side = installedSide(q, src)
	}
	if q.Ref != "" && src.url == "" {
		return res, nil, usage("--ref needs a Git source", "Give the Git URL or repository folder")
	}

	var local install.Local
	packDir := src.dir
	if src.local {
		if local, err = install.ReadLocal(packDir); err != nil {
			return res, nil, err
		}
	}
	targetPack := ""
	if src.local {
		targetPack = packDir
	}
	target, err := install.SelectTarget(install.TargetQuery{
		Side: res.Side, To: q.To, PackDir: targetPack, Local: local, WorkDir: q.WorkDir, Resolver: nil,
	})
	if err != nil {
		return res, nil, err
	}
	res.Target = target.Dir
	// A game would see its mods change under it. A dry run changes nothing.
	if !q.DryRun {
		if err := refuseRunningGame(target.Dir); err != nil {
			return res, nil, err
		}
	}

	var (
		held   = hold.lock
		origin install.Origin
	)
	switch {
	case src.archive != "":
		q.Progress.say(StageUnpack, "unpacking %s", filepath.Base(src.archive))
		tmp, err := os.MkdirTemp("", "packdex-archive-*")
		if err != nil {
			return res, nil, ioError("cannot create a temporary folder", err)
		}
		// The install copies what it needs into the game folder before it changes
		// anything there, so nothing refers to this folder afterwards.
		defer func() { _ = os.RemoveAll(tmp) }()
		packDir = filepath.Join(tmp, "pack")
		if err := unpack(src.archive, packDir); err != nil {
			return res, nil, err
		}
		origin = install.Origin{Type: install.OriginArchive, URL: "", Ref: "", Commit: "", Path: src.archive}
	case src.url != "":
		q.Progress.say(StageGit, "fetching the pack with Git")
		// A dry run must not touch the target, so it checks out elsewhere.
		at := target.Dir
		if q.DryRun {
			if at, err = os.MkdirTemp("", "packdex-dry-run-*"); err != nil {
				return res, nil, ioError("cannot create a temporary folder", err)
			}
			defer func() { _ = os.RemoveAll(at) }()
		}
		if held, err = install.Acquire(at); err != nil {
			return res, nil, err
		}
		defer func() { _ = held.Close() }()
		checkout, err := held.Checkout(ctx, install.GitOptions{URL: src.url, Ref: src.ref, Git: "", Env: nil})
		if err != nil {
			return res, nil, err
		}
		packDir, origin = checkout.Dir, checkout.Origin
	default:
		origin = install.Origin{Type: install.OriginFolder, URL: "", Ref: "", Commit: "", Path: packDir}
	}
	res.Source, res.Commit = origin.Type, origin.Commit

	p, err := OpenPack(packDir)
	if err != nil {
		return res, nil, err
	}
	var warnings []model.Warning
	if src.local && !q.Frozen && lock.Compare(p.Lock, p.Manifest).Stale() {
		q.Progress.say(StageResolve, "resolving changed entries")
		if warnings, err = d.Sync(ctx, p, nil, q.Force); err != nil {
			return res, warnings, err
		}
		if !q.DryRun {
			if err := p.Save(); err != nil {
				return res, warnings, err
			}
		}
	}
	if err := p.CheckLock(); err != nil {
		return res, warnings, err
	}

	want, err := install.BuildWanted(packDir, p.Lock, p.Manifest, res.Side)
	if err != nil {
		return res, warnings, err
	}
	want.Overwrite = q.Overwrite
	if !q.DryRun {
		if held == nil {
			if held, err = install.Acquire(target.Dir); err != nil {
				return res, warnings, err
			}
			defer func() { _ = held.Close() }()
		}
		// Again under the lock: play holds it until its game has started.
		if err := refuseRunningGame(target.Dir); err != nil {
			return res, warnings, err
		}
	}
	fallback := newFallback(p.Lock)
	done, err := install.Install(ctx, install.Options{
		GameDir: target.Dir, Wanted: want, Origin: origin, PackDir: packDir,
		Fetcher: reportingFetcher{inner: d.fetcher(packDir, fallback), progress: q.Progress},
		Lock:    held, DryRun: q.DryRun, Now: d.Now,
	})
	warnings = append(warnings, done.Warnings...)
	warnings = append(warnings, fallback.warnings()...)
	res.Changed, res.Recovered, res.Interrupted = done.Changed, done.Recovered, done.Interrupted
	for _, a := range done.Actions {
		if action, ok := visible(a); ok {
			res.Actions = append(res.Actions, action)
		}
	}
	if err != nil {
		if src.archive != "" {
			err = archiveHint(err, p.Lock)
		}
		return res, warnings, err
	}
	warnings = append(warnings, loaderWarning(target.Dir, want.Minecraft, want.Loader)...)
	// A pack the user works in was just re-resolved, which checks the
	// requirements; only a pack installed exactly as locked needs this.
	if !src.local {
		warnings = append(warnings, requirementWarnings(p.Lock)...)
		problems := slices.DeleteFunc(resolve.CheckMods(p.Lock, p.Manifest, shipsJars(packDir)), func(x resolve.ModProblem) bool {
			return x.Side != model.SideBoth && x.Side != res.Side
		})
		warnings = append(warnings, modWarnings(problems)...)
	}
	if src.local && q.To != "" && !q.DryRun && !hold.forget {
		if err := install.WriteLocal(packDir, local.Set(res.Side, target.Dir)); err != nil {
			return res, warnings, err
		}
	}
	return res, warnings, nil
}

// refuseRunningGame fails when packdex's own launcher runs the game in dir.
func refuseRunningGame(dir string) error {
	status, err := game.StatusOf(dir)
	if err != nil || !status.Running {
		return err
	}
	return &model.Error{
		Code: model.CodeConflict, Message: "the game runs in " + dir, Hint: "Close the game, or wait for it to end",
		Entries: nil, Err: nil,
	}
}

// unpack writes the pack of an archive into dir.
func unpack(archive, dir string) error {
	if _, err := os.Stat(archive); err != nil {
		return &model.Error{
			Code: model.CodePackNotFound, Message: "cannot read the archive " + archive,
			Hint: "Put it back, or name the new one: packdex install <file>", Entries: nil, Err: err,
		}
	}
	im, err := pkgio.ReadPack(archive, pkgio.Limits{Files: 0, TotalSize: 0, Ratio: 0})
	if err != nil {
		return err
	}
	defer func() { _ = im.Close() }()
	return im.Write(dir)
}

// archiveHint adds where to put files that have to be downloaded by hand: an
// archive has no jars/ folder that stays.
func archiveHint(err error, l *lock.Lock) error {
	var me *model.Error
	if !errors.As(err, &me) {
		return err
	}
	_, manual := pkgio.NeedsKey(l)
	if me.Code != model.CodeManualDownload && !slices.ContainsFunc(me.Entries, func(key string) bool { return slices.Contains(manual, key) }) {
		return err
	}
	out := *me
	out.Hint = strings.TrimSpace(me.Hint + "\nMake a pack folder with packdex import, put the files into its jars/ and install that folder")
	return &out
}

// visible leaves out actions that change nothing and need no attention.
func visible(a install.Action) (InstallAction, bool) {
	switch a.Op {
	case install.OpRecord, install.OpLeave, install.OpDrop:
		return InstallAction{Op: "", Path: "", Entry: ""}, false
	case install.OpKeep:
		if a.NewDone {
			return InstallAction{Op: "", Path: "", Entry: ""}, false
		}
	default:
	}
	entry := ""
	if a.Record != nil {
		entry = a.Record.From.Entry
	}
	return InstallAction{Op: a.Op, Path: a.Path, Entry: entry}, true
}

// findSource applies: the named source, else the pack chosen with SelectPack or
// around the working folder, else the origin recorded in the target, else a pack
// of the workspace.
func (d *Deps) findSource(q InstallRequest) (packSource, error) {
	if q.Source != "" {
		if d.selected != "" {
			return packSource{dir: "", local: false, url: "", ref: "", archive: ""}, usage("--pack and a source do not go together", "Drop one of the two")
		}
		return namedSource(q.WorkDir, q.Source, q.Ref)
	}
	root, err := d.selected, error(nil)
	if root == "" {
		root, err = FindPack(q.WorkDir)
	}
	if err == nil {
		return packSource{dir: root, local: true, url: "", ref: "", archive: ""}, nil
	}
	target := q.To
	if target == "" {
		target = q.WorkDir
	}
	state, found, serr := install.ReadState(target)
	if serr != nil {
		return packSource{dir: "", local: false, url: "", ref: "", archive: ""}, serr
	}
	origin := state.Pack.Origin
	switch {
	case found && origin.Type == install.OriginGit:
		ref := q.Ref
		if ref == "" {
			ref = origin.Ref
		}
		return packSource{dir: "", local: false, url: origin.URL, ref: ref, archive: ""}, nil
	case found && origin.Type == install.OriginArchive:
		return packSource{dir: "", local: false, url: "", ref: "", archive: origin.Path}, nil
	case found && origin.Type == install.OriginFolder:
		return packSource{dir: origin.Path, local: false, url: "", ref: "", archive: ""}, nil
	}
	if root, err = d.findPack(q.WorkDir); err != nil {
		return packSource{dir: "", local: false, url: "", ref: "", archive: ""}, err
	}
	return packSource{dir: root, local: true, url: "", ref: "", archive: ""}, nil
}

// namedSource tells a pack folder and an archive from a Git remote. A file that
// is no zip goes to Git, which can read a bundle. With a ref the argument is
// always a repository.
func namedSource(workDir, arg, ref string) (packSource, error) {
	out := packSource{dir: "", local: false, url: arg, ref: ref, archive: ""}
	path := absFrom(workDir, arg)
	if pkgio.IsArchive(path) {
		return packSource{dir: "", local: false, url: "", ref: "", archive: path}, nil
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return out, nil
	}
	out.url = path
	if ref != "" {
		return out, nil
	}
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(path, name))
		return err == nil
	}
	switch {
	case has(manifest.Filename):
		return packSource{dir: path, local: false, url: "", ref: "", archive: ""}, nil
	case has(".git") || has("HEAD"):
		return out, nil
	}
	return out, &model.Error{
		Code: model.CodePackNotFound, Message: arg + " is neither a pack folder nor a Git repository", Hint: "",
		Entries: nil, Err: nil,
	}
}

// installedSide is the default side: that of the install being updated. In a
// pack folder the target is run/<side>, so only --to is looked at.
func installedSide(q InstallRequest, src packSource) model.Side {
	target := q.To
	if target == "" && !src.local {
		target = q.WorkDir
	}
	if target != "" {
		// A broken state file is reported by the install itself.
		if state, found, err := install.ReadState(target); err == nil && found {
			return state.Side
		}
	}
	return model.SideClient
}

// requirementWarnings reports the locked jars whose stored requirements the
// pack itself does not satisfy. Resolution rejects those, so this fires only
// when a lock was made with --force or by an older packdex, and for packs
// installed exactly as locked, which are never re-resolved.
func requirementWarnings(l *lock.Lock) []model.Warning {
	var out []model.Warning
	for _, key := range slices.Sorted(maps.Keys(l.Entries)) {
		e := l.Entries[key]
		if e.Type != model.TypeMod || len(e.Requirements) == 0 {
			continue
		}
		for _, u := range loader.CheckRequirements(l.Minecraft, l.Loader, e.Requirements) {
			if len(u.Ranges) == 0 {
				continue // unreadable ranges were reported when the pack was resolved
			}
			out = append(out, model.Warning{
				Code:    model.CodeLoaderUnsatisfied,
				Message: fmt.Sprintf("%s needs %s %s, but the pack has %s", key, u.ID, strings.Join(u.Ranges, " and "), u.Have),
				Entries: []string{key},
			})
		}
	}
	return out
}

// loaderWarning compares the loader version that a server or launcher folder has with the
// one the pack needs. Folders that do not show it give no warning.
func loaderWarning(gameDir, minecraft string, wanted model.Loader) []model.Warning {
	installer, err := loader.Server(wanted.Name)
	if err != nil {
		return nil
	}
	spec, ok := installer.ServerInstall(minecraft, wanted.Version, runtime.GOOS)
	if !ok {
		return nil
	}
	// The folder may be named <minecraft>-<version>.
	versions, folder := path.Split(spec.VersionDir)
	prefix := strings.TrimSuffix(folder, wanted.Version)
	entries, err := fs.ReadDir(os.DirFS(gameDir), path.Clean(versions))
	if err != nil {
		return nil
	}
	var found []string
	for _, e := range entries {
		if name, ok := strings.CutPrefix(e.Name(), prefix); ok && e.IsDir() {
			found = append(found, name)
		}
	}
	if len(found) == 0 || slices.Contains(found, wanted.Version) {
		return nil
	}
	return []model.Warning{{
		Code: WarnLoaderMismatch,
		Message: fmt.Sprintf("the game folder has %s %s, but the pack needs %s; install that version",
			loader.Display(wanted.Name), strings.Join(found, ", "), wanted.Version),
		Entries: nil,
	}}
}

// fallback knows the other platform's file of entries whose pairing proves both
// are identical. The fetcher still verifies what it serves against the hash of
// the file the lock names, and the lock is not changed.
type fallback struct {
	others map[string]otherFile // by the sha512 of the locked file

	mu   sync.Mutex
	used map[string][]string // entry keys by reason
}

type otherFile struct {
	key string
	ref model.FileRef
}

func newFallback(l *lock.Lock) *fallback {
	f := &fallback{others: map[string]otherFile{}, mu: sync.Mutex{}, used: map[string][]string{}}
	for key, e := range l.Entries {
		ref, ok := e.Files[e.Source.Counterpart()]
		if !ok || !e.Pairing.Exact() || e.File().Hashes.SHA512 == "" {
			continue
		}
		ref.Source = e.Source.Counterpart()
		f.others[e.File().Hashes.SHA512] = otherFile{key: key, ref: ref}
	}
	return f
}

func (f *fallback) warnings() []model.Warning {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []model.Warning
	for _, reason := range slices.Sorted(maps.Keys(f.used)) {
		keys := slices.Sorted(slices.Values(f.used[reason]))
		out = append(out, model.Warning{
			Code:    WarnFallback,
			Message: reason + "; downloaded the identical file from the other platform for " + strings.Join(keys, ", "),
			Entries: keys,
		})
	}
	return out
}

// fallbackReason says why the other platform's identical file may be used after
// err, or "" when it may not.
func fallbackReason(err error) string {
	switch {
	case platformDown(err):
		return "a platform is down"
	case model.CodeOf(err) == model.CodeKeyMissing:
		return "there is no CurseForge API key"
	case model.CodeOf(err) == model.CodeManualDownload:
		return "CurseForge does not give these files to other tools"
	}
	return ""
}

// platformDown reports failures that the other platform may not share.
func platformDown(err error) bool {
	var me *model.Error
	if !errors.As(err, &me) {
		return false
	}
	return me.Code == model.CodeNetwork || me.Code == model.CodePlatform || me.Code == model.CodeRateLimited
}
