package app

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/rigerc/packdex/internal/fetch"
	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/resolve"
)

// Sync re-resolves the stale entries of p plus the named keys, validates the
// result and puts it in p.Lock. force accepts declared incompatibilities and unmet requirements. It
// writes nothing; call Save afterwards. On an error p is unchanged.
func (d *Deps) Sync(ctx context.Context, p *Pack, keys []string, force bool) ([]model.Warning, error) {
	warnings, _, err := d.sync(ctx, p, keys, force, nil)
	return warnings, err
}

// sync is Sync that also tells the optional dependencies of new files. The
// entries named in leave are not added to the lock.
func (d *Deps) sync(ctx context.Context, p *Pack, keys []string, force bool, leave []string) ([]model.Warning, []resolve.Optional, error) {
	stale := lock.Compare(p.Lock, p.Manifest)
	added := slices.DeleteFunc(stale.Added, func(key string) bool { return slices.Contains(leave, key) })
	all := slices.Concat(keys, added, stale.Changed)
	slices.Sort(all)

	fetcher := d.Fetcher(p.Dir)
	var mu sync.Mutex
	broken := map[string]model.Warning{}
	resolver := &resolve.Resolver{
		Platforms: d.Platforms, Catalog: nil, GitHub: nil, Concurrency: d.Config.Concurrency, Force: force, Leave: leave,
		Fetch: func(ctx context.Context, key string, f model.FileRef) (resolve.Download, error) {
			got, err := fetcher.Fetch(ctx, f)
			if err != nil {
				return resolve.Download{}, err
			}
			read, err := jar.Read(got.Path, p.Manifest.Loader.Name)
			if err != nil {
				mu.Lock()
				broken[key] = model.Warning{Code: model.CodeIntegrity, Message: key + ": cannot read the mod metadata in " + f.Filename + ": " + err.Error(), Entries: []string{key}}
				mu.Unlock()
			}
			return resolve.Download{Hashes: got.Hashes, Size: got.Size, Metadata: read}, nil
		},
	}
	// A nil pointer in an interface would not compare equal to nil.
	if d.Catalog != nil {
		resolver.Catalog = d.Catalog
	}
	if d.GitHub != nil {
		resolver.GitHub = d.GitHub
	}

	result, err := resolver.Resolve(ctx, p.Manifest, p.Lock, slices.Compact(all))
	if err != nil {
		return nil, nil, err
	}
	readCached(ctx, fetcher, result.Lock)
	if err := lock.Validate(result.Lock, p.Manifest); err != nil {
		return nil, nil, err
	}
	unlisted := shipsJars(p.Dir)
	problems := resolve.NewModProblems(resolve.CheckMods(p.Lock, p.Manifest, unlisted), resolve.CheckMods(result.Lock, p.Manifest, unlisted || len(resolve.Unlocked(result.Lock, p.Manifest)) > 0))
	p.Lock = result.Lock
	warnings := slices.Concat(result.Warnings, modWarnings(problems))
	for _, key := range slices.Sorted(maps.Keys(broken)) {
		warnings = append(warnings, broken[key])
	}
	return warnings, result.Optional, nil
}

// waiting lists the CurseForge entries that cannot be locked for want of an API
// key.
func (d *Deps) waiting(p *Pack) []string {
	if d.Platforms[model.CurseForge] != nil {
		return nil
	}
	var out []string
	for _, key := range lock.Compare(p.Lock, p.Manifest).Added {
		_, locked := p.Lock.Entries[key]
		if e, _, _ := p.Manifest.Find(key); e.Source == model.CurseForge && !locked {
			out = append(out, key)
		}
	}
	return out
}

// readCached reads the jars of the mods again, as far as that needs no
// download, so that what an import left unread, and what an older packdex read
// wrongly, are filled in from the jar. l is changed.
func readCached(ctx context.Context, fetcher *fetch.Fetcher, l *lock.Lock) {
	for _, key := range slices.Sorted(maps.Keys(l.Entries)) {
		e := l.Entries[key]
		if e.Type != model.TypeMod {
			continue
		}
		got, ok := fetcher.Cached(ctx, e.File())
		if !ok {
			continue
		}
		// A broken jar was reported when it was resolved.
		if read, err := jar.Read(got.Path, l.Loader.Name); err == nil {
			resolve.ReadInto(&e, l.Loader.Name, read)
			l.Entries[key] = e
		}
	}
}

// shipsJars reports whether the pack has mod jars among its plain files, which
// the lock knows nothing about.
func shipsJars(dir string) bool {
	found, err := fs.Glob(os.DirFS(dir), "files/*/mods/*.jar")
	return err != nil || len(found) > 0
}

func modWarnings(problems []resolve.ModProblem) []model.Warning {
	out := make([]model.Warning, len(problems))
	for i, p := range problems {
		out[i] = model.Warning{Code: p.Code, Message: p.String(), Entries: []string{p.Key}}
	}
	return out
}

// onDisk is the content of both files when the pack was read; nil means the
// file did not exist.
type onDisk struct {
	manifest []byte
	lock     []byte
}

// Save writes p.Source and p.Lock so that a failure leaves both files as they
// were. Unchanged files are not rewritten. It refuses when either file changed
// since it was read.
func (p *Pack) Save() error { return p.save(os.Rename) }

type pending struct {
	path      string
	temp      string // "" when nothing changes
	old, next []byte
}

func (p *Pack) save(rename func(from, to string) error) error {
	encoded, err := lock.Encode(p.Lock)
	if err != nil {
		return err
	}
	files := []*pending{
		{path: filepath.Join(p.Dir, manifest.Filename), temp: "", old: p.disk.manifest, next: p.Source},
		{path: filepath.Join(p.Dir, lock.Filename), temp: "", old: p.disk.lock, next: encoded},
	}
	if err := replaceFiles(files, rename); err != nil {
		return err
	}
	p.disk = onDisk{manifest: bytes.Clone(p.Source), lock: encoded}
	p.HasLock = true
	return nil
}

// saveManifest is Save for a change that has nothing to do with the lock, which
// it neither creates nor rewrites.
func (p *Pack) saveManifest() error {
	files := []*pending{{path: filepath.Join(p.Dir, manifest.Filename), temp: "", old: p.disk.manifest, next: p.Source}}
	if err := replaceFiles(files, os.Rename); err != nil {
		return err
	}
	p.disk.manifest = bytes.Clone(p.Source)
	return nil
}

// replaceFiles writes all files, or leaves all as they were.
func replaceFiles(files []*pending, rename func(from, to string) error) error {
	defer func() {
		for _, f := range files {
			if f.temp != "" {
				_ = os.Remove(f.temp) // already gone after a rename
			}
		}
	}()
	// Both temporary files exist before either target changes, so that most
	// failures, such as a full disk, happen while nothing has changed.
	for _, f := range files {
		if err := f.prepare(); err != nil {
			return err
		}
	}
	var done []*pending
	for _, f := range files {
		if f.temp == "" {
			continue
		}
		if err := rename(f.temp, f.path); err != nil {
			return errors.Join(writeError(f.path, err), restore(done))
		}
		done = append(done, f)
	}
	return nil
}

// prepare checks that the target still is what was read and writes the new
// content beside it.
func (f *pending) prepare() error {
	// A symlinked file is replaced at its destination, keeping the link.
	if target, err := filepath.EvalSymlinks(f.path); err == nil {
		f.path = target
	}
	mode := fs.FileMode(0o644)
	have, err := os.ReadFile(f.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		have = nil
	case err != nil:
		return writeError(f.path, err)
	default:
		info, err := os.Stat(f.path)
		if err != nil {
			return writeError(f.path, err)
		}
		mode = info.Mode().Perm()
	}
	if (have == nil) != (f.old == nil) || !bytes.Equal(have, f.old) {
		name := filepath.Base(f.path)
		return &model.Error{Code: model.CodeConflict, Message: name + " changed on disk while packdex was running", Hint: "Run the command again", Entries: nil, Err: nil}
	}
	if have != nil && bytes.Equal(have, f.next) {
		return nil
	}
	f.temp, err = writeTemp(f.path, f.next, mode)
	if err != nil {
		return writeError(f.path, err)
	}
	return nil
}

func writeTemp(path string, data []byte, mode fs.FileMode) (name string, err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tmp.Close(), os.Remove(tmp.Name()))
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return "", err
	}
	if err := tmp.Chmod(mode); err != nil {
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	return tmp.Name(), tmp.Close()
}

// restore puts back the files already replaced.
func restore(done []*pending) error {
	var failed []error
	for _, f := range done {
		if f.old == nil {
			failed = append(failed, os.Remove(f.path))
			continue
		}
		info, err := os.Stat(f.path)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		temp, err := writeTemp(f.path, f.old, info.Mode().Perm())
		if err == nil {
			err = os.Rename(temp, f.path)
		}
		failed = append(failed, err)
	}
	if err := errors.Join(failed...); err != nil {
		return &model.Error{Code: model.CodeInternal, Message: "could not restore the previous file", Hint: "Restore it from version control", Entries: nil, Err: err}
	}
	return nil
}

func writeError(path string, err error) error {
	return &model.Error{Code: model.CodeInternal, Message: "cannot write " + filepath.Base(path), Hint: "Check the permissions of the pack folder", Entries: nil, Err: err}
}
