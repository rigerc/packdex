// Package workspace holds the template that packdex repo writes into a new
// multi-pack workspace, and the plan and write logic for it.
package workspace

import (
	"embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

//go:embed all:assets
var assets embed.FS

// RefPlaceholder stands for the packdex ref that CI installs. It is replaced
// with the pin when the files are planned. It is also what the setup action
// compares against: when the placeholder survives, the action fails with a
// message instead of installing something unpinned.
const RefPlaceholder = "__PACKDEX_REF__"

// GoVersion is the Go version that CI installs packdex with. It must match the
// go directive of go.mod; a test of this package checks that.
const GoVersion = "1.27.5"

// Executable are the modes that written files get: 0755 for scripts, 0644 for
// the rest, both shared through Git.
const (
	ScriptMode fs.FileMode = 0o755
	TextMode   fs.FileMode = 0o644
)

// File is one file of the template.
type File struct {
	Path string // slash-separated, relative to the workspace root
	Data []byte
	Mode fs.FileMode
}

// The files that the command treats in a special way.
const (
	// SetupAction holds the ref that CI installs.
	SetupAction = ".github/actions/setup-packdex/action.yml"
	// SiteWorkflow publishes the site, so it is only written when asked for.
	SiteWorkflow = ".github/workflows/site.yml"
	// HooksFolder holds the Git hooks. Git runs them only when core.hooksPath
	// names this folder.
	HooksFolder = ".githooks"
	// RebuildScript is what the hooks run, so it is left out with them.
	RebuildScript = "scripts/rebuild-site.sh"
)

// installedRe finds the ref in the install step of the setup action.
var installedRe = regexp.MustCompile(`cmd/packdex@'([A-Za-z0-9._+-]+)'`)

// InstalledRef gives the ref that the setup action in dir installs, or "" when
// there is no such file, or no ref was filled in yet.
func InstalledRef(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(SetupAction))) // #nosec G304 -- inside the chosen folder
	if err != nil {
		return ""
	}
	if m := installedRe.FindSubmatch(data); m != nil && string(m[1]) != RefPlaceholder {
		return string(m[1])
	}
	return ""
}

// repin changes the ref of an existing setup action and nothing else in it. It
// returns nil when there is nothing to change.
func repin(old []byte, pin string) []byte {
	m := installedRe.FindSubmatch(old)
	if pin == "" || m == nil || string(m[1]) == pin {
		return nil
	}
	// Quoted, the ref stands in the check and in the install step only.
	return []byte(strings.ReplaceAll(string(old), "'"+string(m[1])+"'", "'"+pin+"'"))
}

// Decision says what happens to one file. Create writes a new one, Update
// keeps it and adds the missing lines or the pin, Skip leaves it alone.
type Decision int

const (
	// Create writes a new file.
	Create Decision = iota
	// Update keeps the file and adds the missing lines or the pin.
	Update
	// Skip leaves the file alone.
	Skip
)

// Planned is one file and what happens to it.
type Planned struct {
	File
	Decision Decision
}

// Plan is what packdex repo would write into a folder.
type Plan struct {
	Dir   string // absolute target folder
	Items []Planned
	Pin   string // the ref that CI installs; "" is none
}

// Ref patterns derive the ref that CI installs from a packdex version.
// GoReleaser strips the v from a tag; pseudo-versions and commits go as they
// are, and a git describe loses its distance count.
var (
	semverRe   = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
	pseudoRe   = regexp.MustCompile(`^v[0-9A-Za-z.+-]*-\d{14}-[0-9a-f]{7,14}(\+incompatible)?$`)
	describeRe = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?-\d+-g([0-9a-f]{7,64})$`)
	commitRe   = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
	allowedRe  = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)
)

// Ref turns a packdex version into the ref that CI installs, or says that the
// version is not one: a dev or dirty build has no ref to install.
func Ref(version string) (string, bool) {
	v := strings.TrimSpace(version)
	switch {
	case v == "", v == "dev", strings.Contains(v, "dirty"), strings.Contains(v, "snapshot"):
		return "", false
	}
	if m := describeRe.FindStringSubmatch(v); m != nil {
		return m[2], true
	}
	if commitRe.MatchString(v) {
		return v, true
	}
	if pseudoRe.MatchString(v) {
		return v, true
	}
	if semverRe.MatchString(v) {
		if !strings.HasPrefix(v, "v") {
			v = "v" + v
		}
		return v, true
	}
	return "", false
}

// CheckRef rejects a ref that would not be safe in the shell command of the
// setup action.
func CheckRef(ref string) error {
	if !allowedRe.MatchString(ref) {
		return &model.Error{
			Code:    model.CodeUsage,
			Message: "The pin may hold only letters, digits, dots, underscores, dashes and plus signs",
			Hint:    "Give a tag, such as v1.2.3, or a commit",
			Entries: nil, Err: nil,
		}
	}
	return nil
}

// gitignore are the lines that a workspace's .gitignore holds. A file that
// exists only gains the missing ones.
var gitignore = []string{
	"# Site generated for several packs by packdex site",
	"/website/",
}

// gitattributes are the same for .gitattributes.
var gitattributes = []string{
	"# Shell scripts keep their line endings on every system.",
	"*.sh text eol=lf",
	".githooks/* text eol=lf",
}

// mergeable are the files that gain missing lines instead of being skipped.
var mergeable = map[string][]string{
	".gitignore":     gitignore,
	".gitattributes": gitattributes,
}

// files lists the template files with the pin filled in, sorted by path.
func files(pin string) ([]File, error) {
	var out []File
	err := fs.WalkDir(assets, "assets", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := assets.ReadFile(path)
		if err != nil {
			return err
		}
		mode := TextMode
		if strings.HasSuffix(path, ".sh") || strings.HasPrefix(path, "assets/"+HooksFolder+"/") {
			mode = ScriptMode
		}
		content := data
		if pin != "" {
			content = []byte(strings.ReplaceAll(string(data), RefPlaceholder, pin))
		}
		out = append(out, File{Path: strings.TrimPrefix(path, "assets/"), Data: content, Mode: mode})
		return nil
	})
	if err != nil {
		return nil, &model.Error{Code: model.CodeInternal, Message: "cannot read the workspace template", Hint: "", Entries: nil, Err: err}
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// merge appends the missing lines of the template to an existing file. It
// returns the new content, or nil when nothing is missing.
func merge(old []byte, lines []string) []byte {
	have := strings.Split(strings.ReplaceAll(string(old), "\r\n", "\n"), "\n")
	var add []string
	for _, line := range lines {
		if !slices.Contains(have, line) {
			add = append(add, line)
		}
	}
	if add == nil {
		return nil
	}
	out := string(old)
	for _, line := range add {
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += line + "\n"
	}
	return []byte(out)
}

// NewPlan lists what packdex repo would write into dir. It reads the target
// folder but writes nothing; Apply carries the plan out.
func NewPlan(dir string, pin string) (*Plan, error) {
	if pin != "" {
		if err := CheckRef(pin); err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(dir)
	switch {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return nil, ioError("cannot read "+dir, err)
	case err == nil && info.Mode()&fs.ModeSymlink != 0:
		return nil, unsafe(dir)
	case err == nil && !info.IsDir():
		return nil, usage(dir+" is not a folder", "Choose a folder for the workspace, or run packdex repo in a new one")
	}
	list, err := files(pin)
	if err != nil {
		return nil, err
	}
	p := &Plan{Dir: dir, Pin: pin}
	for _, f := range list {
		path := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := refuseLinks(dir, f.Path); err != nil {
			return nil, err
		}
		item := Planned{File: f, Decision: Create}
		old, err := os.ReadFile(path) // #nosec G304 -- inside the chosen folder
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return nil, ioError("cannot read "+f.Path, err)
		default:
			var changed []byte
			if lines, ok := mergeable[f.Path]; ok {
				changed = merge(old, lines)
			} else if f.Path == SetupAction {
				changed = repin(old, pin)
			}
			item.Decision = Skip
			if changed != nil {
				item.Decision, item.Data = Update, changed
			}
		}
		p.Items = append(p.Items, item)
	}
	return p, nil
}

// refuseLinks walks the path of one file from the target folder and refuses a
// symlink, so nothing is written through one.
func refuseLinks(dir, path string) error {
	cur := dir
	for _, part := range strings.Split(path, "/") {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil // below a missing folder there can be no link
		case err != nil:
			return ioError("cannot read "+path, err)
		case info.Mode()&fs.ModeSymlink != 0:
			return unsafe(cur)
		}
	}
	return nil
}

// Apply carries the plan out. Created and updated files are written; skipped
// ones are left alone. Creates are exclusive, and a symlink is refused.
func (p *Plan) Apply() error {
	for _, item := range p.Items {
		if item.Decision == Skip {
			continue
		}
		path := filepath.Join(p.Dir, filepath.FromSlash(item.Path))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return ioError("cannot create "+filepath.Dir(item.Path), err)
		}
		if err := write(item, path); err != nil {
			return err
		}
	}
	return nil
}

func write(item Planned, path string) error {
	if item.Decision == Create {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, item.Mode) //nolint:gosec // the path was checked for symlinks
		if err != nil {
			if errors.Is(err, fs.ErrExist) {
				return conflict(path + " appeared while packdex ran")
			}
			return ioError("cannot create "+item.Path, err)
		}
		_, werr := f.Write(item.Data)
		if err := errors.Join(werr, f.Close()); err != nil {
			return ioError("cannot write "+item.Path, err)
		}
		return nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return conflict(path + " went away while packdex ran")
	}
	if err != nil {
		return ioError("cannot read "+item.Path, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return unsafe(path)
	}
	if err := os.WriteFile(path, item.Data, item.Mode); err != nil {
		return ioError("cannot write "+item.Path, err)
	}
	return nil
}

func usage(message, hint string) error {
	return &model.Error{Code: model.CodeUsage, Message: message, Hint: hint, Entries: nil, Err: nil}
}

func unsafe(path string) error {
	return &model.Error{
		Code:    model.CodeUnsafePath,
		Message: "refusing to write through the symlink " + path,
		Hint:    "Remove the link, or choose another folder",
		Entries: nil, Err: nil,
	}
}

func conflict(message string) error {
	return &model.Error{
		Code:    model.CodeConflict,
		Message: message,
		Hint:    "Run packdex repo again to see the folder as it is now",
		Entries: nil, Err: nil,
	}
}

func ioError(message string, err error) error {
	return &model.Error{Code: model.CodeInternal, Message: message, Hint: "", Entries: nil, Err: err}
}
