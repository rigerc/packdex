package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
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
