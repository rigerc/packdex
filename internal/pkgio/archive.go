package pkgio

import (
	"archive/zip"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// Limits bounds what an import reads.
type Limits struct {
	Files     int   // entries in an archive
	TotalSize int64 // unpacked bytes
	Ratio     int64 // unpacked to packed, per file
}

const (
	maxFiles = 100_000
	maxTotal = 4 << 30
	maxRatio = 200
	// ratioFloor lets small, very repetitive files through: a few hundred
	// bytes of blank config can beat any ratio and harm nothing.
	ratioFloor = 1 << 20
	// maxMetadata bounds a file that is parsed in memory.
	maxMetadata = 16 << 20
)

// source reads files of a zip or folder while counting what comes out.
type source struct {
	limits Limits
	read   int64

	zr    *zip.ReadCloser
	files map[string]*zip.File // by name below the pack root

	root *os.Root // set for a folder
}

func openSource(name string, limits Limits) (*source, error) {
	if limits.Files <= 0 {
		limits.Files = maxFiles
	}
	if limits.TotalSize <= 0 {
		limits.TotalSize = maxTotal
	}
	if limits.Ratio <= 0 {
		limits.Ratio = maxRatio
	}
	s := &source{limits: limits, read: 0, zr: nil, files: nil, root: nil}
	info, err := os.Stat(name)
	if err != nil {
		e := invalid("cannot open the pack to import")
		e.Err = err
		return nil, e
	}
	if info.IsDir() {
		if s.root, err = os.OpenRoot(name); err != nil {
			e := invalid("cannot open the pack folder")
			e.Err = err
			return nil, e
		}
		return s, nil
	}
	if s.zr, err = zip.OpenReader(name); err != nil {
		if s.zr != nil {
			_ = s.zr.Close()
		}
		e := invalid("the file is not a readable zip archive")
		e.Err = err
		return nil, e
	}
	if err := s.index(); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

// index checks every name in the archive, whether or not it is ever read.
func (s *source) index() error {
	if len(s.zr.File) > s.limits.Files {
		return invalid("the archive holds more than %d files", s.limits.Files)
	}
	seen := map[string]bool{}
	files := map[string]*zip.File{}
	for _, f := range s.zr.File {
		name, isDir := strings.CutSuffix(f.Name, "/")
		if err := model.CheckRelPath(name); err != nil {
			return err
		}
		if f.Mode()&fs.ModeSymlink != 0 {
			return failf(model.CodeUnsafePath, "Remove the link from the archive", "%s is a symlink", name)
		}
		if isDir || f.Mode().IsDir() {
			continue
		}
		folded := model.FoldPath(name)
		if seen[folded] {
			return failf(model.CodeUnsafePath, "Rename one of the files", "the archive holds %s twice", name)
		}
		seen[folded] = true
		files[name] = f
	}
	s.files = files

	// A packwiz zip often wraps everything in one folder, and so does a zip of a
	// repository that GitHub makes.
	if s.has(manifest.Filename) || s.has("modrinth.index.json") || s.has("manifest.json") || s.has("pack.toml") {
		return nil
	}
	prefix := ""
	for name := range files {
		if dir, base := path.Split(name); base == "pack.toml" && (prefix == "" || len(dir) < len(prefix)) {
			prefix = dir
		}
	}
	if packs := packFolders(files); len(packs) > 0 && (prefix == "" || strings.Count(packs[0], "/") <= strings.Count(prefix, "/")) {
		if len(packs) > 1 {
			return failf(model.CodeImportInvalid, "Unpack it and import the pack you want, or zip that folder alone",
				"the archive holds several packs: %s", strings.Join(packs, ", "))
		}
		prefix = packs[0]
	}
	if prefix != "" {
		s.files = map[string]*zip.File{}
		for name, f := range files {
			if rest, ok := strings.CutPrefix(name, prefix); ok {
				// Without its folder a name may be one that is refused, such as .packdex/.
				if err := model.CheckRelPath(rest); err != nil {
					return err
				}
				s.files[rest] = f
			}
		}
	}
	return nil
}

// packFolders lists the folders nearest to the root that hold a packdex pack, each
// with a slash at the end.
func packFolders(files map[string]*zip.File) []string {
	var found []string
	for _, name := range sortedKeys(files) {
		dir, base := path.Split(name)
		if base != manifest.Filename {
			continue
		}
		if len(found) > 0 {
			switch have := strings.Count(found[0], "/"); {
			case strings.Count(dir, "/") > have:
				continue
			case strings.Count(dir, "/") < have:
				found = nil
			}
		}
		found = append(found, dir)
	}
	return found
}

// executable reports whether an archive stores name as executable.
func (s *source) executable(name string) bool {
	f, ok := s.files[name]
	return ok && f.Mode()&0o111 != 0
}

func (s *source) close() {
	// Both are read-only, so a close error changes nothing.
	if s.zr != nil {
		_ = s.zr.Close()
	}
	if s.root != nil {
		_ = s.root.Close()
	}
}

func (s *source) isDir() bool { return s.root != nil }

func (s *source) has(name string) bool {
	if s.root != nil {
		_, err := s.root.Lstat(name)
		return err == nil
	}
	_, ok := s.files[name]
	return ok
}

// names lists the archive's files; a folder has no list.
func (s *source) names() []string { return sortedKeys(s.files) }

// copy writes one file to w, stopping when a limit is passed.
func (s *source) copy(w io.Writer, name string) error {
	if err := model.CheckRelPath(name); err != nil {
		return err
	}
	var r io.ReadCloser
	limit := s.limits.TotalSize - s.read
	ratioLimited := false
	if s.root != nil {
		parts := strings.Split(name, "/")
		for i := range parts {
			info, err := s.root.Lstat(strings.Join(parts[:i+1], "/"))
			if err != nil {
				return invalid("the pack lists %s, which cannot be read", name)
			}
			if info.Mode()&fs.ModeSymlink != 0 {
				return failf(model.CodeUnsafePath, "Replace the link with a file", "%s passes through a symlink", name)
			}
			if i == len(parts)-1 && !info.Mode().IsRegular() {
				return invalid("%s is not a regular file", name)
			}
		}
		f, err := s.root.Open(name)
		if err != nil {
			return invalid("cannot open %s", name)
		}
		r = f
	} else {
		f, ok := s.files[name]
		if !ok {
			return invalid("the archive does not hold %s", name)
		}
		packed := int64(f.CompressedSize64) //nolint:gosec // a negative result only tightens the limit
		if byRatio := max(packed*s.limits.Ratio, ratioFloor); packed < s.limits.TotalSize/s.limits.Ratio && byRatio < limit {
			limit, ratioLimited = byRatio, true
		}
		opened, err := f.Open()
		if err != nil {
			return invalid("cannot open %s in the archive", name)
		}
		r = opened
	}
	defer func() { _ = r.Close() }()

	n, err := io.Copy(w, io.LimitReader(r, limit+1))
	s.read += n
	if err != nil {
		e := invalid("cannot unpack %s", name)
		e.Err = err
		return e
	}
	if n > limit {
		if ratioLimited {
			return invalid("%s unpacks to more than %d times its packed size", name, s.limits.Ratio)
		}
		return invalid("the pack unpacks to more than %d bytes", s.limits.TotalSize)
	}
	return nil
}

// bytes reads a metadata file into memory.
func (s *source) bytes(name string) ([]byte, error) {
	w := &capped{data: nil, name: name}
	if err := s.copy(w, name); err != nil {
		return nil, err
	}
	return w.data, nil
}

type capped struct {
	data []byte
	name string
}

// Write implements io.Writer.
func (c *capped) Write(p []byte) (int, error) {
	if len(c.data)+len(p) > maxMetadata {
		return 0, invalid("%s is too large", c.name)
	}
	c.data = append(c.data, p...)
	return len(p), nil
}
