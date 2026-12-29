package install

import (
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

const (
	dirMode  os.FileMode = 0o755
	fileMode os.FileMode = 0o644
)

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// hashFile returns the sha512 and size of a regular file.
func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path) //nolint:gosec // paths are validated by the callers
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha512.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// writeTemp streams r into a new synced file next to dst and returns its name
// and sha512.
func writeTemp(dst string, r io.Reader, mode os.FileMode) (name, sum string, err error) {
	f, err := os.CreateTemp(filepath.Dir(dst), ".packdex-*")
	if err != nil {
		return "", "", err
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}()
	h := sha512.New()
	if _, err = io.Copy(io.MultiWriter(f, h), r); err != nil {
		return "", "", err
	}
	if err = f.Chmod(mode); err != nil {
		return "", "", err
	}
	if err = f.Sync(); err != nil {
		return "", "", err
	}
	if err = f.Close(); err != nil {
		return "", "", err
	}
	return f.Name(), hex.EncodeToString(h.Sum(nil)), nil
}

// writeAtomic replaces dst with data in one rename.
func writeAtomic(dst string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(dst), ".packdex-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close())
	if err != nil {
		return err
	}
	if err := os.Rename(f.Name(), dst); err != nil {
		return err
	}
	syncDir(filepath.Dir(dst))
	return nil
}

// syncDir makes renames durable. Windows cannot sync a directory, so failures
// are ignored.
func syncDir(dir string) {
	d, err := os.Open(dir) //nolint:gosec // paths are validated by the callers
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}

// hashIn is hashFile for a path confined to root.
func hashIn(root *os.Root, rel string) (string, error) {
	f, err := root.Open(rel)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha512.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func existsIn(root *os.Root, rel string) bool {
	_, err := root.Lstat(rel)
	return err == nil
}

// move renames src to dst, which must be free, without ever leaving root.
// Across volumes (a mounted subfolder) it copies first, so dst still appears in
// one rename.
func move(root *os.Root, src, dst string) error {
	if err := root.MkdirAll(path.Dir(dst), dirMode); err != nil {
		return err
	}
	if existsIn(root, dst) {
		return &fs.PathError{Op: "move", Path: dst, Err: fs.ErrExist}
	}
	err := root.Rename(src, dst)
	if err == nil || !isCrossDevice(err) {
		return err
	}
	if err := copyAcross(root, src, dst); err != nil {
		return err
	}
	return root.Remove(src)
}

func copyAcross(root *os.Root, src, dst string) (err error) {
	info, err := root.Lstat(src)
	if err != nil {
		return err
	}
	in, err := root.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	// A leftover from an interrupted copy is only ever a partial copy.
	tmp := dst + ".packdex-copy"
	if err := root.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	out, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Sync(), out.Close()); err == nil {
		err = root.Rename(tmp, dst)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}
