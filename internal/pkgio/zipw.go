package pkgio

import (
	"archive/zip"
	"bytes"
	"cmp"
	"compress/flate"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// dosEpoch is 1980-01-01 in the MS-DOS date format of a zip header.
const dosEpoch = 1<<5 | 1

// zipEntry is a file to archive, from memory or from disk.
type zipEntry struct {
	name string
	data []byte
	path string // used when set
	exec bool   // stored as executable
}

func dataEntry(name string, data []byte) zipEntry {
	return zipEntry{name: name, data: data, path: "", exec: false}
}

func fileEntry(name, abs string) zipEntry {
	return zipEntry{name: name, data: nil, path: abs, exec: false}
}

func (e zipEntry) size() (int64, error) {
	if e.path == "" {
		return int64(len(e.data)), nil
	}
	info, err := os.Stat(e.path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func (e zipEntry) open() (io.ReadCloser, error) {
	if e.path == "" {
		return io.NopCloser(bytes.NewReader(e.data)), nil
	}
	return os.Open(e.path)
}

// method is how to store the file. Import refuses a larger file that shrinks too
// much, since that is what a zip bomb looks like, so such a file is not packed.
func (e zipEntry) method() (uint16, error) {
	switch strings.ToLower(path.Ext(e.name)) {
	case ".jar", ".zip", ".png":
		return zip.Store, nil // already compressed
	}
	size, err := e.size()
	if err != nil || size <= ratioFloor {
		return zip.Deflate, err
	}
	var packed counter
	fw, err := flate.NewWriter(&packed, flate.DefaultCompression)
	if err != nil {
		return 0, err
	}
	if err := e.copyTo(fw); err != nil {
		return 0, err
	}
	if err := fw.Close(); err != nil {
		return 0, err
	}
	if size > int64(packed)*maxRatio {
		return zip.Store, nil
	}
	return zip.Deflate, nil
}

func (e zipEntry) copyTo(w io.Writer) error {
	r, err := e.open()
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	return cmp.Or(err, r.Close())
}

type counter int64

// Write implements io.Writer.
func (c *counter) Write(p []byte) (int, error) {
	*c += counter(len(p))
	return len(p), nil
}

// writeZip writes a reproducible archive: the same entries give the same bytes.
func writeZip(target string, entries []zipEntry) error {
	slices.SortFunc(entries, func(a, b zipEntry) int { return cmp.Compare(a.name, b.name) })
	seen := map[string]bool{}
	for _, e := range entries {
		if err := model.CheckRelPath(e.name); err != nil {
			return err
		}
		folded := model.FoldPath(e.name)
		if seen[folded] {
			return failf(model.CodeConflict, "Rename one of the files", "two files would be stored as %s", e.name)
		}
		seen[folded] = true
	}
	return atomicFile(target, func(w io.Writer) error {
		zw := zip.NewWriter(w)
		for _, e := range entries {
			if err := addEntry(zw, e); err != nil {
				return fmt.Errorf("add %s: %w", e.name, err)
			}
		}
		return zw.Close()
	})
}

func addEntry(zw *zip.Writer, e zipEntry) error {
	// Leaving Modified zero keeps the writer from adding a timestamp field.
	var h zip.FileHeader
	h.Name = e.name
	method, err := e.method()
	if err != nil {
		return err
	}
	h.Method = method
	h.ModifiedDate = dosEpoch //nolint:staticcheck // the only way to set a date without an extended field
	h.SetMode(0o644)
	if e.exec {
		h.SetMode(0o755)
	}
	w, err := zw.CreateHeader(&h)
	if err != nil {
		return err
	}
	return e.copyTo(w)
}

func writeAtomic(target string, data []byte) error {
	return atomicFile(target, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// atomicFile writes beside target and renames, so target is never partial.
func atomicFile(target string, write func(io.Writer) error) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".packdex-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err := write(tmp); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(target), err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("set permissions: %w", err)
	}
	if err := cmp.Or(tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("flush %s: %w", filepath.Base(target), err)
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return fmt.Errorf("replace %s: %w", filepath.Base(target), err)
	}
	return nil
}
