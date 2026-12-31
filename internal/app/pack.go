package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/workspace"
)

// Pack is an opened pack folder.
type Pack struct {
	Dir      string
	Source   []byte // packdex.toml as read
	Manifest *manifest.Manifest
	Lock     *lock.Lock // never nil; empty when HasLock is false
	HasLock  bool

	disk onDisk // what Save expects to find
}

// FindPack searches upwards from dir for packdex.toml.
func FindPack(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for cur := abs; ; cur = filepath.Dir(cur) {
		if info, err := os.Stat(filepath.Join(cur, manifest.Filename)); err == nil && !info.IsDir() {
			return cur, nil
		}
		if filepath.Dir(cur) == cur {
			return "", &model.Error{Code: model.CodePackNotFound, Message: "no packdex.toml in " + abs + " or any parent folder", Hint: "Run packdex init, or give a pack folder with --dir", Entries: nil, Err: nil}
		}
	}
}

// SelectPack makes every command of this run use the named pack of the workspace
// around dir, whatever pack dir is in. The name is that of its folder; packs/ may
// come before it.
func (d *Deps) SelectPack(dir, name string) error {
	if name == "" {
		return usage("--pack is empty", "Give the folder name of a pack in packs/")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	root, names := workspace.Find(abs)
	want := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(name)), workspace.PacksFolder+"/")
	if slices.Contains(names, want) {
		d.selected = filepath.Join(root, workspace.PacksFolder, want)
		return nil
	}
	if len(names) == 0 {
		return &model.Error{
			Code: model.CodePackNotFound, Message: "--pack " + name + ": there is no workspace with packs around " + abs,
			Hint: "A workspace has its packs in packs/<name>. Outside a Git repository, run packdex in the folder that holds packs/, or use --dir", Entries: nil, Err: nil,
		}
	}
	return &model.Error{Code: model.CodePackNotFound, Message: "no pack " + name + " in " + root, Hint: "Choose one of these", Entries: names, Err: nil}
}

// UsePack settles which pack a run from dir works on, so that this is asked
// before anything else is.
func (d *Deps) UsePack(dir string) error {
	_, err := d.findPack(dir)
	return err
}

// findPack returns the pack that a run from dir works on (SPEC section 8.2): the
// selected one, else the pack around dir, else one of the workspace around dir.
func (d *Deps) findPack(dir string) (string, error) {
	pack, err := d.findIfClear(dir)
	if model.CodeOf(err) != model.CodePackNotFound {
		return pack, err
	}
	abs, aerr := filepath.Abs(dir)
	if aerr != nil {
		return "", aerr
	}
	root, names := workspace.Find(abs)
	if len(names) < 2 { // findIfClear takes the only one
		return "", err
	}
	if d.ChoosePack == nil {
		return "", &model.Error{Code: model.CodePackAmbiguous, Message: root + " has several packs", Hint: "Choose one with --pack <name>", Entries: names, Err: nil}
	}
	i, err := d.ChoosePack(names)
	if err != nil {
		return "", err
	}
	return d.remember(abs, root, names[i]), nil
}

// findIfClear is findPack for commands that also work without a pack: when the
// workspace has several it does not ask, and there is none.
func (d *Deps) findIfClear(dir string) (string, error) {
	if d.selected != "" {
		return d.selected, nil
	}
	pack, err := FindPack(dir)
	if model.CodeOf(err) != model.CodePackNotFound {
		return pack, err
	}
	abs, aerr := filepath.Abs(dir)
	if aerr != nil {
		return "", aerr
	}
	if pack, ok := d.found[abs]; ok {
		return pack, nil
	}
	root, names := workspace.Find(abs)
	if len(names) != 1 {
		return "", err
	}
	if d.FoundPack != nil {
		d.FoundPack(names[0])
	}
	return d.remember(abs, root, names[0]), nil
}

func (d *Deps) remember(dir, root, name string) string {
	if d.found == nil {
		d.found = map[string]string{}
	}
	d.found[dir] = filepath.Join(root, workspace.PacksFolder, name)
	return d.found[dir]
}

// openFrom opens the pack that findPack returns.
func (d *Deps) openFrom(dir string) (*Pack, error) {
	root, err := d.findPack(dir)
	if err != nil {
		return nil, err
	}
	return OpenPack(root)
}

// openIfClear opens the pack that findIfClear returns.
func (d *Deps) openIfClear(dir string) (*Pack, error) {
	root, err := d.findIfClear(dir)
	if err != nil {
		return nil, err
	}
	return OpenPack(root)
}

// OpenPack reads the pack in dir. It checks the shape of both files, not
// staleness; see CheckLock.
func OpenPack(dir string) (*Pack, error) {
	src, err := os.ReadFile(filepath.Join(dir, manifest.Filename)) // #nosec G304 -- the pack chosen by the user
	if err != nil {
		return nil, &model.Error{Code: model.CodePackNotFound, Message: "cannot read packdex.toml", Hint: "", Entries: nil, Err: err}
	}
	m, err := manifest.Parse(src)
	if err != nil {
		return nil, err
	}
	p := &Pack{Dir: dir, Source: src, Manifest: m, HasLock: false, Lock: &lock.Lock{Minecraft: m.Minecraft, Loader: m.Loader, Entries: map[string]lock.Entry{}}, disk: onDisk{manifest: src, lock: nil}}
	data, err := os.ReadFile(filepath.Join(dir, lock.Filename)) // #nosec G304 -- as above
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, &model.Error{Code: model.CodeLockInvalid, Message: "cannot read packdex.lock", Hint: "", Entries: nil, Err: err}
	}
	p.disk.lock = data
	p.Lock, err = lock.Parse(data)
	p.HasLock = true
	return p, err
}

// CheckLock fails when the lock is stale or invalid.
func (p *Pack) CheckLock() error {
	if s := lock.Compare(p.Lock, p.Manifest); s.Stale() {
		entries := append(append(append([]string{}, s.Added...), s.Removed...), s.Changed...)
		return &model.Error{Code: model.CodeLockStale, Message: "packdex.lock does not match packdex.toml", Hint: "Run packdex install, then commit packdex.lock", Entries: entries, Err: nil}
	}
	return lock.Validate(p.Lock, p.Manifest)
}
