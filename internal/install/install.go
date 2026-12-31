package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/rigerc/packdex/internal/fetch"
	"github.com/rigerc/packdex/internal/model"
)

// Fetcher downloads and verifies files. *fetch.Fetcher satisfies it.
type Fetcher interface {
	FetchAll(ctx context.Context, files map[string]model.FileRef) (map[string]fetch.Result, error)
}

// Options configures one install or update.
type Options struct {
	GameDir string
	Wanted  Wanted // from BuildWanted; set Wanted.Overwrite for --overwrite
	Origin  Origin
	PackDir string // the pack folder, to refuse installing over it
	Fetcher Fetcher
	// Lock is a lock already held on GameDir, such as for a Git checkout.
	Lock   *Lock
	DryRun bool
	Now    func() time.Time // default time.Now

	hook func(step string) error // crash tests stop here
}

// Result says what was, or with DryRun would be, done.
type Result struct {
	Actions  []Action
	Warnings []model.Warning
	Changed  bool // files or state changed
	// Recovered is set when an interrupted install was finished first.
	Recovered bool
	// Interrupted is set by a dry run that found one; it has no plan.
	Interrupted bool
}

// Install brings the game folder to the wanted state. A failure before the
// swap, such as a download, changes no game file.
func Install(ctx context.Context, opts Options) (Result, error) {
	var res Result
	game, err := filepath.Abs(opts.GameDir)
	if err != nil {
		return res, ioFail(err, "cannot resolve %s", opts.GameDir)
	}
	if opts.PackDir != "" && !within(filepath.Join(game, metaDir), opts.PackDir) {
		if err := CheckTarget(game, opts.PackDir, nil); err != nil {
			return res, err
		}
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.DryRun {
		return dryRun(game, opts)
	}
	held := opts.Lock
	if held == nil {
		if held, err = Acquire(game); err != nil {
			return res, err
		}
		defer func() { _ = held.Close() }()
	} else if held.game != game {
		return res, fail(model.CodeInternal, "", nil, "the lock is for %s, not %s", held.game, game)
	}
	if err := checkMeta(game); err != nil {
		return res, err
	}
	recovered, found, err := recoverTransaction(ctx, game, opts.hook)
	if err != nil {
		return res, err
	}
	res, state, err := plan(game, opts)
	res.Recovered = found
	res.Warnings = append(recovered, res.Warnings...)
	if err != nil {
		return res, err
	}
	return res, apply(ctx, game, opts, state, &res)
}

func dryRun(game string, opts Options) (Result, error) {
	var res Result
	if err := checkMeta(game); err != nil {
		return res, err
	}
	if exists(filepath.Join(game, metaDir, transactionName)) {
		res.Interrupted, res.Changed = true, true
		return res, nil
	}
	res, state, err := plan(game, opts)
	if err != nil {
		return res, err
	}
	old, found, err := ReadState(game)
	if err != nil {
		return res, err
	}
	res.Changed = !found || old.Pack != state.Pack || old.Loader != state.Loader || old.Minecraft != state.Minecraft ||
		!maps.Equal(old.Files, state.Files) || slices.ContainsFunc(res.Actions, moves)
	res.Warnings = warnings(res.Actions, ".packdex/backup/")
	return res, nil
}

// moves reports whether an action touches a game file.
func moves(a Action) bool {
	switch a.Op {
	case OpWrite, OpReplace, OpBackup, OpMerge, OpDelete:
		return true
	case OpKeep:
		return !a.NewDone
	default:
		return false
	}
}

// plan reads the state and disk and returns the actions and the next state.
func plan(game string, opts Options) (Result, State, error) {
	var res Result
	want := opts.Wanted
	state, found, err := ReadState(game)
	if err != nil {
		return res, State{}, err
	}
	if found && state.Side != want.Side {
		return res, State{}, fail(model.CodeConflict, "Install each side into its own folder", nil,
			"%s holds a %s install, not a %s install", game, state.Side, want.Side)
	}
	paths := scanPaths(want, state)
	disk, err := ScanDisk(game, paths)
	if err != nil {
		return res, State{}, err
	}
	res.Actions = PlanInstall(want, state, disk)
	if want.Side == model.SideClient {
		if err := planOptions(game, want, res.Actions); err != nil {
			return res, State{}, err
		}
	}
	if err := checkBlocked(game, res.Actions); err != nil {
		return res, State{}, err
	}
	next := State{
		Side: want.Side, Pack: PackInfo{Name: want.Name, Version: want.Version, Origin: opts.Origin},
		Minecraft: want.Minecraft, Loader: want.Loader, Files: map[string]FileState{},
	}
	for _, a := range res.Actions {
		if a.Record != nil {
			next.Files[a.Path] = *a.Record
		}
	}
	return res, next, nil
}

// scanPaths lists everything PlanInstall may ask about, including the name a
// .new file would get.
func scanPaths(want Wanted, state State) []string {
	taken := map[string]bool{}
	paths := slices.Sorted(maps.Keys(state.Files))
	for p := range want.Files {
		paths = append(paths, p)
	}
	for _, p := range paths {
		taken[model.FoldPath(p)] = true
	}
	for p := range want.Files {
		name := p + ".new"
		for taken[model.FoldPath(name)] {
			name += ".new"
		}
		paths = append(paths, name)
	}
	return paths
}

// checkBlocked stops before any change when a folder, link or file is in the
// way of a write and this plan does not remove it.
func checkBlocked(game string, actions []Action) error {
	removed := map[string]bool{}
	for _, a := range actions {
		if a.Disk != nil && (a.Op == OpDelete || a.Op == OpReplace || a.Op == OpBackup) {
			removed[model.FoldPath(a.Disk.Name)] = true
		}
	}
	blocked := func(rel, why string) error {
		return fail(model.CodeConflict, "Move it out of the way and install again", nil, "%s %s", rel, why)
	}
	for _, a := range actions {
		if a.Record == nil {
			continue
		}
		if a.Disk != nil && a.Disk.Irregular && !emptiedBy(game, a.Disk.Name, removed) {
			return blocked(a.Disk.Name, "is a folder or link where the pack has a file")
		}
		if a.NewDisk != nil && a.NewDisk.Irregular {
			return blocked(a.NewDisk.Name, "is a folder or link")
		}
		for dir := path.Dir(a.Path); dir != "."; dir = path.Dir(dir) {
			full, err := model.SafeJoin(game, dir)
			if err != nil {
				// A file higher up makes this one unreachable; it is found next.
				if _, statErr := os.Lstat(filepath.Join(game, filepath.FromSlash(dir))); statErr != nil {
					continue
				}
				return err
			}
			info, err := os.Stat(full)
			if err == nil && !info.IsDir() && !removed[model.FoldPath(dir)] {
				return blocked(dir, "is a file where the pack has a folder")
			}
		}
	}
	return nil
}

// emptiedBy reports whether rel is a folder holding only files being removed.
func emptiedBy(game, rel string, removed map[string]bool) bool {
	root := filepath.Join(game, filepath.FromSlash(rel))
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return false
	}
	found := false
	err := filepath.WalkDir(root, func(full string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		sub, err := filepath.Rel(game, full)
		if err != nil || !removed[model.FoldPath(filepath.ToSlash(sub))] {
			return errors.New("kept")
		}
		found = true
		return nil
	})
	return err == nil && found
}

// apply stages every new file, writes the transaction and runs it.
func apply(ctx context.Context, game string, opts Options, next State, res *Result) error {
	root, err := os.OpenRoot(game)
	if err != nil {
		return ioFail(err, "cannot open %s", game)
	}
	defer func() { _ = root.Close() }()
	a := &applier{game: game, root: root, tx: transaction{}, committed: false, hook: opts.hook}
	a.tx.Version = transactionVersion
	a.tx.ID = backupID(a.meta(backupName), opts.Now())
	a.tx.Warnings = warnings(res.Actions, ".packdex/backup/"+a.tx.ID)
	res.Warnings = append(res.Warnings, a.tx.Warnings...)
	planned := len(a.tx.Warnings)

	data, err := EncodeState(next)
	if err != nil {
		return err
	}
	a.tx.State = string(data)
	ops, sources := operations(res.Actions)
	merged := map[string][]byte{}
	for _, action := range res.Actions {
		if action.Op == OpMerge {
			merged[action.Path] = action.Content
		}
	}
	a.tx.Ops = ops
	old, err := os.ReadFile(a.meta(stateName))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ioFail(err, "cannot read state.json")
	}
	if len(ops) == 0 && string(old) == a.tx.State {
		return nil
	}
	if err := a.stage(ctx, opts, sources, merged); err != nil {
		return err
	}
	if err := a.unchanged(); err != nil {
		return errors.Join(err, os.RemoveAll(a.meta(stagingName)))
	}
	encoded, err := encodeJSON(a.tx)
	if err != nil {
		return err
	}
	if err := writeAtomic(a.meta(transactionName), encoded, fileMode); err != nil {
		return ioFail(err, "cannot write transaction.json")
	}
	if err := a.step("transaction"); err != nil {
		return err
	}
	res.Changed = true
	err = a.apply(ctx)
	res.Warnings = append(res.Warnings, a.tx.Warnings[planned:]...)
	return err
}

// operations turns actions into file operations; sources[i] is the wanted file
// op i writes.
func operations(actions []Action) (ops []txOp, sources []string) {
	add := func(op txOp, source string) {
		ops = append(ops, op)
		sources = append(sources, source)
	}
	for _, a := range actions {
		var sum string
		if a.Record != nil {
			sum = a.Record.SHA512
		}
		switch a.Op {
		case OpWrite:
			add(txOp{Remove: "", RemoveSHA: "", Backup: false, Write: a.Path, WriteSHA: sum}, a.Path)
		case OpReplace, OpBackup:
			add(txOp{
				Remove: a.Disk.Name, RemoveSHA: a.Disk.SHA512, Backup: a.Op == OpBackup,
				Write: a.Path, WriteSHA: sum,
			}, a.Path)
		case OpMerge:
			add(txOp{
				Remove: a.Disk.Name, RemoveSHA: a.Disk.SHA512, Backup: true,
				Write: a.Path, WriteSHA: hashOf(a.Content),
			}, a.Path)
		case OpDelete:
			add(txOp{Remove: a.Disk.Name, RemoveSHA: a.Disk.SHA512, Backup: false, Write: "", WriteSHA: ""}, "")
		case OpKeep:
			if a.NewDone {
				continue
			}
			op := txOp{Remove: "", RemoveSHA: "", Backup: false, Write: a.NewPath, WriteSHA: sum}
			if a.NewDisk != nil {
				op.Remove, op.RemoveSHA, op.Backup = a.NewDisk.Name, a.NewDisk.SHA512, true
			}
			add(op, a.Path)
		default:
		}
	}
	return ops, sources
}

// backupID names a backup folder that does not exist yet.
func backupID(dir string, now time.Time) string {
	base := now.UTC().Format("20060102-150405")
	id := base
	for i := 2; exists(filepath.Join(dir, id)); i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	return id
}

// stage downloads and copies every new file into staging and verifies it. merged
// holds the content of files that packdex made itself, by path.
func (a *applier) stage(ctx context.Context, opts Options, sources []string, merged map[string][]byte) error {
	downloads := map[string]model.FileRef{}
	for _, p := range sources {
		if f, ok := opts.Wanted.Files[p]; ok && f.From.Entry != "" {
			downloads[f.From.Entry] = f.Ref
		}
	}
	var fetched map[string]fetch.Result
	if len(downloads) > 0 {
		if opts.Fetcher == nil {
			return fail(model.CodeInternal, "", nil, "no fetcher for %d downloads", len(downloads))
		}
		var err error
		if fetched, err = opts.Fetcher.FetchAll(ctx, downloads); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(a.meta(stagingName, "new"), dirMode); err != nil {
		return ioFail(err, "cannot create the staging folder")
	}
	for i, p := range sources {
		if p == "" {
			continue
		}
		f := opts.Wanted.Files[p]
		source := f.Local
		if f.From.Entry != "" {
			source = fetched[f.From.Entry].Path
		}
		content, isMerged := merged[p]
		var err error
		if isMerged {
			err = a.stageFrom(i, bytes.NewReader(content), f)
		} else {
			err = a.stageOne(i, source, f)
		}
		if err != nil {
			return errors.Join(err, os.RemoveAll(a.meta(stagingName)))
		}
		if err := a.step("staged %d", i); err != nil {
			return err
		}
	}
	return nil
}

func (a *applier) stageOne(i int, source string, f WantedFile) error {
	in, err := os.Open(source) //nolint:gosec // the pack file or the verified cache entry
	if err != nil {
		return ioFail(err, "cannot read %s%s", f.From.File, f.From.Entry)
	}
	defer func() { _ = in.Close() }()
	return a.stageFrom(i, in, f)
}

func (a *applier) stageFrom(i int, in io.Reader, f WantedFile) error {
	// A replaced file keeps its permissions, such as a private server.properties.
	mode := fileMode
	if f.Exec {
		mode = dirMode
	}
	op := a.tx.Ops[i]
	existing := op.Remove
	if existing == "" {
		existing = op.Write
	}
	if full, err := a.gamePath(existing); err == nil {
		if info, err := a.root.Lstat(full); err == nil && info.Mode().IsRegular() {
			mode = info.Mode().Perm()
		}
	}
	tmp, sum, err := writeTemp(a.meta(stagingName, "new", strconv.Itoa(i)), in, mode|0o200)
	if err != nil {
		return ioFail(err, "cannot stage %s", op.Write)
	}
	if sum != op.WriteSHA {
		_ = os.Remove(tmp)
		return fail(model.CodeIntegrity, "Run the command again", nil,
			"%s does not have the expected sha512", f.From.File+f.From.Entry)
	}
	if err := os.Rename(tmp, a.meta(stagingName, "new", strconv.Itoa(i))); err != nil {
		return ioFail(err, "cannot stage %s", op.Write)
	}
	return nil
}

// unchanged checks, after the downloads, that the disk is still as planned.
func (a *applier) unchanged() error {
	changed := func(rel string) error {
		return fail(model.CodeConflict, "Run the command again", nil, "%s changed while installing", rel)
	}
	removes := map[string]bool{}
	for _, op := range a.tx.Ops {
		if op.Remove == "" {
			continue
		}
		removes[model.FoldPath(op.Remove)] = true
		full, err := a.gamePath(op.Remove)
		if err != nil {
			return err
		}
		if sum, err := hashIn(a.root, full); err != nil || sum != op.RemoveSHA {
			return changed(op.Remove)
		}
	}
	for _, op := range a.tx.Ops {
		if op.Write == "" || removes[model.FoldPath(op.Write)] {
			continue
		}
		full, err := a.gamePath(op.Write)
		if err != nil {
			continue // a file being removed is in the way until then
		}
		if info, err := a.root.Lstat(full); err == nil && !info.IsDir() {
			return changed(op.Write)
		}
	}
	return nil
}
