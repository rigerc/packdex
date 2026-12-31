package pkgio

import (
	"archive/zip"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// packLayers are the folders of a pack whose files an archive holds.
var packLayers = []string{"files/common/", "files/client/", "files/server/"}

// ReadPack reads a packdex archive: a zip of a pack folder. Any other format is
// an error. It asks no platform and downloads nothing.
func ReadPack(archive string, limits Limits) (*Imported, error) {
	src, err := openSource(archive, limits)
	if err != nil {
		return nil, err
	}
	defer src.close()
	if src.isDir() || !src.has(manifest.Filename) {
		return nil, failf(model.CodeImportInvalid, "Make a pack from it with packdex import, then install that",
			"%s is not a packdex archive", filepath.Base(archive))
	}
	var none ImportOptions
	return build(none, src, (*builder).packdex)
}

// IsArchive reports whether name is a zip file, of whatever format.
func IsArchive(name string) bool {
	info, err := os.Stat(name)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	zr, err := zip.OpenReader(name)
	if zr != nil {
		_ = zr.Close()
	}
	return err == nil
}

// packdex takes the pack over as it is. Nothing is resolved or rewritten, so
// each entry keeps its source, both platform records and its pairing.
func (b *builder) packdex() error {
	var err error
	if b.out.manifestData, err = b.src.bytes(manifest.Filename); err != nil {
		return err
	}
	if b.out.Manifest, err = manifest.Parse(b.out.manifestData); err != nil {
		return err
	}
	const hint = "Run packdex install in the original pack, then export it again"
	if !b.src.has(lock.Filename) {
		return failf(model.CodeLockStale, hint, "the archive has no %s", lock.Filename)
	}
	if b.out.lockData, err = b.src.bytes(lock.Filename); err != nil {
		return err
	}
	if b.out.Lock, err = lock.Parse(b.out.lockData); err != nil {
		return err
	}
	if lock.Compare(b.out.Lock, b.out.Manifest).Stale() {
		return failf(model.CodeLockStale, hint, "%s in the archive does not match %s", lock.Filename, manifest.Filename)
	}
	if err := lock.Validate(b.out.Lock, b.out.Manifest); err != nil {
		return err
	}
	for _, name := range b.src.names() {
		if !inLayer(name) || ignoredFile(path.Base(name)) {
			continue
		}
		staged, err := b.extract(name)
		if err != nil {
			return err
		}
		if err := b.keep(name, staged); err != nil {
			return err
		}
		b.out.Files[len(b.out.Files)-1].exec = b.src.executable(name)
	}
	return b.localJars()
}

func inLayer(name string) bool {
	for _, layer := range packLayers {
		if strings.HasPrefix(name, layer) {
			return true
		}
	}
	return false
}

// localJars takes the jars that the lock names. Others in jars/ belong to no
// entry.
func (b *builder) localJars() error {
	done := map[string]bool{}
	for _, key := range sortedKeys(b.out.Lock.Entries) {
		e := b.out.Lock.Entries[key]
		if e.Source != model.Local {
			continue
		}
		ref := e.File()
		if !b.src.has(ref.Path) {
			return invalid("the archive does not hold %s, the file of %s", ref.Path, key)
		}
		staged, err := b.extract(ref.Path)
		if err != nil {
			return err
		}
		if err := checkFile(staged, "sha512", ref.Hashes.SHA512, ref.Path); err != nil {
			return err
		}
		if done[ref.Path] {
			continue
		}
		done[ref.Path] = true
		if err := b.keep(ref.Path, staged); err != nil {
			return err
		}
	}
	return nil
}

// NeedsKey lists the entries that cannot be downloaded without a CurseForge API
// key, and those that have to be downloaded by hand. An entry whose file is
// proven identical to the one on Modrinth is in neither.
func NeedsKey(l *lock.Lock) (key, manual []string) {
	for _, name := range sortedKeys(l.Entries) {
		e := l.Entries[name]
		if e.Source != model.CurseForge {
			continue
		}
		if _, ok := e.Files[model.Modrinth]; ok && e.Pairing.Exact() {
			continue
		}
		if allowed := e.File().Distribution; allowed != nil && !*allowed {
			manual = append(manual, name)
			continue
		}
		key = append(key, name)
	}
	return key, manual
}

// checkReadable refuses an archive that packdex would not read back.
func checkReadable(entries []zipEntry) error {
	if len(entries) > maxFiles {
		return failf(model.CodeConflict, "Remove files from files/", "the pack has more than %d files", maxFiles)
	}
	var total int64
	for _, e := range entries {
		size, err := e.size()
		if err != nil {
			return fmt.Errorf("read %s: %w", e.name, err)
		}
		total += size
	}
	if total > maxTotal {
		return failf(model.CodeConflict, "Remove files from files/", "the pack has more than %d bytes of files", int64(maxTotal))
	}
	return nil
}
