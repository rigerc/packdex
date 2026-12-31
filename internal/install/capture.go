package install

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// CaptureOptions describes a capture from a game folder into a pack.
type CaptureOptions struct {
	GameDir string
	PackDir string
	State   State // from ReadState; gives the side and what was installed
	// Paths are game folder paths to copy, files or folders. Without any,
	// changes are only listed.
	Paths []string
	// Options are globs over the keys of options.txt. They add keys to the pack's
	// file, or limit what a new one gets.
	Options []string
}

// CaptureStatus says how a game file differs from the pack.
type CaptureStatus string

// Capture statuses.
const (
	CaptureNew     CaptureStatus = "new"     // not in files/
	CaptureChanged CaptureStatus = "changed" // differs from files/
)

// Captured is one differing file.
type Captured struct {
	Path   string // game folder path
	Status CaptureStatus
	Dest   string // pack path it is or would be copied to
}

// CaptureResult lists the differences, sorted by path, and whether they were
// copied.
type CaptureResult struct {
	Files  []Captured
	Copied bool
}

// Folders never listed: worlds, logs, downloads and what a server or launcher
// puts there itself. Naming a path explicitly still reaches them. Below the top
// level only caches are skipped, since a config folder may use the other names.
var (
	captureSkipTop = map[string]bool{
		metaDir: true, "mods": true, "saves": true, "logs": true, "crash-reports": true,
		"libraries": true, "versions": true, "screenshots": true, "backups": true,
	}
	captureSkipAny = map[string]bool{"cache": true, ".cache": true, "caches": true}
)

type capturer struct {
	opts      CaptureOptions
	pack      map[string]packFile
	installed map[string]FileState // keyed by folded path
	found     map[string]Captured
	content   map[string][]byte // what to write instead of a copy, by game path
}

// Capture compares the game folder with files/ and, with paths, copies the
// differences into the pack: back into the side folder a file came from, else
// into files/common. A file the user has not touched since packdex wrote it is
// not a difference, so a newer pack version is never reverted.
func Capture(opts CaptureOptions) (CaptureResult, error) {
	var res CaptureResult
	side := opts.State.Side
	if side != model.SideClient && side != model.SideServer {
		return res, fail(model.CodeStateInvalid, "Run packdex install first", nil,
			"%s has no install state", opts.GameDir)
	}
	if err := CheckTarget(opts.GameDir, opts.PackDir, nil); err != nil {
		return res, err
	}
	// WalkDir would not enter a game folder that is itself a link.
	resolved, err := ResolvePath(opts.GameDir)
	if err != nil {
		return res, ioFail(err, "cannot resolve %s", opts.GameDir)
	}
	opts.GameDir = resolved
	pack, err := packFiles(opts.PackDir, side)
	if err != nil {
		return res, err
	}
	c := capturer{opts: opts, pack: pack, installed: map[string]FileState{}, found: map[string]Captured{}, content: map[string][]byte{}}
	for p, f := range opts.State.Files {
		c.installed[model.FoldPath(p)] = f
	}
	roots := opts.Paths
	if len(roots) == 0 {
		roots = []string{"."}
	}
	for _, root := range roots {
		if err := c.walk(root); err != nil {
			return res, err
		}
	}
	for _, p := range slices.Sorted(maps.Keys(c.found)) {
		res.Files = append(res.Files, c.found[p])
	}
	if len(opts.Paths) == 0 {
		return res, nil
	}
	// Every destination is checked before the first copy.
	targets := make([]string, len(res.Files))
	for i, f := range res.Files {
		if targets[i], err = packPath(opts.PackDir, f.Dest); err != nil {
			return res, err
		}
	}
	for i, f := range res.Files {
		if content, ok := c.content[f.Path]; ok {
			if err := writePack(targets[i], content); err != nil {
				return res, ioFail(err, "cannot write %s", f.Dest)
			}
			continue
		}
		if err := copyFile(filepath.Join(opts.GameDir, filepath.FromSlash(f.Path)), targets[i]); err != nil {
			return res, ioFail(err, "cannot copy %s into the pack", f.Path)
		}
	}
	res.Copied = true
	return res, nil
}

func (c *capturer) walk(root string) error {
	full := c.opts.GameDir
	clean := path.Clean(strings.ReplaceAll(root, string(filepath.Separator), "/"))
	if clean != "." {
		if err := checkPath(clean); err != nil {
			return err
		}
		first, _, _ := strings.Cut(clean, "/")
		if strings.EqualFold(first, "mods") {
			return fail(model.CodeUsage, "Add mods with packdex add", nil, "%s cannot be captured", clean)
		}
		var err error
		if full, err = model.SafeJoin(c.opts.GameDir, clean); err != nil {
			return err
		}
		info, err := os.Lstat(full)
		if errors.Is(err, fs.ErrNotExist) {
			return fail(model.CodeNotFound, "Paths are relative to the game folder", nil, "%s does not exist", clean)
		}
		if err != nil {
			return ioFail(err, "cannot read %s", clean)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fail(model.CodeUnsafePath, "Capture the file it points to", nil, "%s is a symlink", clean)
		}
	}
	err := filepath.WalkDir(full, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(c.opts.GameDir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			// A folder with level.dat is a world, whatever its name.
			name := strings.ToLower(d.Name())
			skip := captureSkipAny[name] || captureSkipTop[name] && !strings.Contains(rel, "/")
			if p != full && (skip || exists(filepath.Join(p, "level.dat"))) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || ignoredNames[d.Name()] {
			return nil
		}
		if p != full && noise(d.Name()) {
			return nil
		}
		// Names that no pack may hold are left alone rather than stopping a listing.
		if checkPath(rel) != nil {
			return nil
		}
		return c.compare(rel, p)
	})
	if err != nil {
		var known *model.Error
		if errors.As(err, &known) {
			return err
		}
		return ioFail(err, "cannot read %s", clean)
	}
	return nil
}

func noise(name string) bool {
	lower := strings.ToLower(name)
	for _, suffix := range []string{".log", ".log.gz", ".new", ".lock", ".tmp"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

func (c *capturer) compare(rel, full string) error {
	fold := model.FoldPath(rel)
	installed, known := c.installed[fold]
	if known && installed.From.Entry != "" {
		return nil // a downloaded file
	}
	if c.opts.State.Side == model.SideClient && isOptions(rel) {
		return c.compareOptions(rel, full, known)
	}
	sum, _, err := hashFile(full)
	if err != nil {
		return ioFail(err, "cannot read %s", rel)
	}
	if known && installed.SHA512 == sum {
		return nil
	}
	f := Captured{Path: rel, Status: CaptureNew, Dest: "files/common/" + rel}
	if in, ok := c.pack[fold]; ok {
		packSum, _, err := hashFile(in.local)
		if err != nil {
			return ioFail(err, "cannot read %s", in.from)
		}
		if packSum == sum {
			return nil
		}
		f.Status, f.Dest = CaptureChanged, in.from
	}
	c.found[rel] = f
	return nil
}

// packPath resolves a pack path for writing. No part of it may be a link, which
// would send the copy elsewhere.
func packPath(packDir, rel string) (string, error) {
	if err := checkPath(rel); err != nil {
		return "", err
	}
	full := packDir
	for _, segment := range strings.Split(rel, "/") {
		full = filepath.Join(full, segment)
		info, err := os.Lstat(full)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", ioFail(err, "cannot inspect %s", rel)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return "", fail(model.CodeUnsafePath, "Symlinks are not allowed in files/", nil, "%s passes through a symlink", rel)
		}
	}
	return full, nil
}

func writePack(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), dirMode); err != nil {
		return err
	}
	return writeAtomic(dst, data, fileMode)
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), dirMode); err != nil {
		return err
	}
	in, err := os.Open(src) //nolint:gosec // a checked path in the game folder
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	mode := fileMode
	if info.Mode()&0o111 != 0 {
		mode = dirMode
	}
	tmp, _, err := writeTemp(dst, in, mode)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
