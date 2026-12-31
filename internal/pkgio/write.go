package pkgio

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// Write places the pack into dir, which must be empty or missing. A failure
// leaves dir as it was. packdex.toml appears last.
func (im *Imported) Write(dir string) (err error) {
	manifestData, lockData := im.manifestData, im.lockData
	if manifestData == nil {
		if manifestData, err = manifest.Render(im.Manifest); err != nil {
			return fmt.Errorf("render manifest: %w", err)
		}
		if lockData, err = lock.Encode(im.Lock); err != nil {
			return fmt.Errorf("encode lock: %w", err)
		}
	}

	created := false
	existing, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("create the pack folder: %w", err)
		}
		created = true
	case err != nil:
		return fmt.Errorf("read the target folder: %w", err)
	case len(existing) > 0:
		return failf(model.CodeUsage, "Choose an empty folder", "%s is not empty", dir)
	}

	var moved []string
	defer func() {
		if err == nil {
			return
		}
		for _, name := range moved {
			_ = os.RemoveAll(filepath.Join(dir, name))
		}
		if created {
			_ = os.Remove(dir)
		}
	}()

	// Staging inside dir keeps every rename on one file system.
	staging, err := os.MkdirTemp(dir, ".packdex-import-*")
	if err != nil {
		return fmt.Errorf("create staging folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(staging) }()

	for _, f := range im.Files {
		if err := copyInto(staging, f); err != nil {
			return err
		}
	}
	if err := writeAtomic(filepath.Join(staging, lock.Filename), lockData); err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(staging, manifest.Filename), manifestData); err != nil {
		return err
	}

	entries, err := os.ReadDir(staging)
	if err != nil {
		return fmt.Errorf("read staging folder: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Name() != manifest.Filename {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	for _, name := range append(names, manifest.Filename) {
		if err := os.Rename(filepath.Join(staging, name), filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("move %s into place: %w", name, err)
		}
		moved = append(moved, name)
	}
	return nil
}

func copyInto(root string, f File) error {
	target, err := model.SafeJoin(root, f.Path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return fmt.Errorf("create folder for %s: %w", f.Path, err)
	}
	in, err := os.Open(f.staged)
	if err != nil {
		return fmt.Errorf("copy %s: %w", f.Path, err)
	}
	mode := os.FileMode(0o644)
	if f.exec {
		mode = 0o755
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) //nolint:gosec // pack files are shared through Git
	if err != nil {
		return fmt.Errorf("create %s: %w", f.Path, errors.Join(err, in.Close()))
	}
	_, err = io.Copy(out, in)
	if err := cmp.Or(err, out.Close(), in.Close()); err != nil {
		return fmt.Errorf("copy %s: %w", f.Path, err)
	}
	return nil
}
