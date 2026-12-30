package model

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

const (
	maxKey      = 64
	maxRelPath  = 400
	maxFilename = 255
	toolDir     = ".packdex"
)

// ValidKey reports whether key matches SPEC section 1.1.
func ValidKey(key string) bool {
	if key == "" || len(key) > maxKey || key[0] == '-' || key[0] == '_' {
		return false
	}
	for i := range len(key) {
		if !keyByte(rune(key[i])) {
			return false
		}
	}
	return true
}

func keyByte(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_'
}

// KeyFromSlug derives a key from a platform slug (SPEC section 1.1) and
// appends -2, -3... while taken reports the key as used.
func KeyFromSlug(slug string, taken func(string) bool) (string, error) {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(slug) {
		if !keyByte(r) {
			gap = true
			continue
		}
		if gap {
			b.WriteByte('-')
			gap = false
		}
		b.WriteRune(r)
	}
	// A key must start with a letter or digit, so "_" is trimmed from the front too.
	base := strings.TrimRight(strings.TrimLeft(b.String(), "-_"), "-")
	if len(base) > maxKey {
		base = strings.TrimRight(base[:maxKey], "-")
	}
	if base == "" {
		return "", &Error{
			Code: CodeUsage, Message: fmt.Sprintf("cannot derive a key from %q", slug),
			Hint: "Choose a key of lowercase letters, digits, - and _", Entries: nil, Err: nil,
		}
	}
	key := base
	for n := 2; taken(key); n++ {
		suffix := "-" + strconv.Itoa(n)
		key = base[:min(len(base), maxKey-len(suffix))] + suffix
	}
	return key, nil
}

func unsafePath(path, reason string) *Error {
	return &Error{
		Code: CodeUnsafePath, Message: fmt.Sprintf("unsafe path %q: %s", path, reason),
		Hint: "Use a relative path with forward slashes and names that work on every system", Entries: nil, Err: nil,
	}
}

// CheckRelPath validates a stored path against SPEC section 1.2, except for the
// symlink rule. It returns a CodeUnsafePath *Error.
func CheckRelPath(p string) error {
	if !utf8.ValidString(p) {
		return unsafePath(p, "not valid UTF-8")
	}
	if utf8.RuneCountInString(p) > maxRelPath {
		return unsafePath(p, "longer than 400 characters")
	}
	segments := strings.Split(p, "/")
	for _, s := range segments {
		if reason := segmentProblem(s); reason != "" {
			return unsafePath(p, reason)
		}
	}
	if strings.EqualFold(segments[0], toolDir) {
		return unsafePath(p, toolDir+" is reserved for packdex")
	}
	return nil
}

// CheckFilename validates a single path segment used as a file name.
func CheckFilename(name string) error {
	switch {
	case !utf8.ValidString(name):
		return unsafePath(name, "not valid UTF-8")
	case utf8.RuneCountInString(name) > maxFilename:
		return unsafePath(name, "longer than 255 characters")
	case strings.Contains(name, "/"):
		return unsafePath(name, "a file name cannot contain /")
	}
	if reason := segmentProblem(name); reason != "" {
		return unsafePath(name, reason)
	}
	return nil
}

func segmentProblem(s string) string {
	switch {
	case s == "":
		return "empty path or segment (leading, trailing or doubled /)"
	case s == "." || s == "..":
		return ". and .. segments are not allowed"
	case strings.ContainsAny(s, `\:*?"<>|`):
		return `contains one of \ : * ? " < > |`
	case strings.ContainsFunc(s, unicode.IsControl):
		return "contains a control character"
	case strings.HasSuffix(s, ".") || strings.HasSuffix(s, " "):
		return "a name ends in a dot or space"
	case reservedName(s):
		return "a name is reserved on Windows"
	}
	return ""
}

// reservedName matches Windows device names, which stay reserved with any extension.
func reservedName(segment string) bool {
	base, _, _ := strings.Cut(segment, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if len(base) < 4 || base[:3] != "COM" && base[:3] != "LPT" {
		return false
	}
	switch base[3:] {
	case "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³":
		return true
	}
	return false
}

// FoldPath returns the form used to compare paths case-insensitively.
func FoldPath(p string) string {
	// Going through upper case also folds characters such as the long s.
	return strings.Map(func(r rune) rune { return unicode.ToLower(unicode.ToUpper(r)) }, p)
}

// SafeJoin joins root and rel after CheckRelPath, and fails when an existing
// component is a symlink that leaves root.
func SafeJoin(root, rel string) (string, error) {
	if err := CheckRelPath(rel); err != nil {
		return "", err
	}
	realRoot, err := resolveRoot(root)
	if err != nil {
		e := unsafePath(rel, "cannot resolve the target folder "+strconv.Quote(root))
		e.Err = err
		return "", e
	}
	current := realRoot
	for _, segment := range strings.Split(rel, "/") {
		next, err := follow(filepath.Join(current, segment))
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			break // nothing below a missing component can be a link
		}
		if err != nil {
			e := unsafePath(rel, "cannot check a symlink on the way")
			e.Err = err
			return "", e
		}
		inside, err := filepath.Rel(realRoot, next)
		if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
			return "", unsafePath(rel, "a symlink leaves the target folder")
		}
		if first, _, _ := strings.Cut(filepath.ToSlash(inside), "/"); strings.EqualFold(first, toolDir) {
			return "", unsafePath(rel, "a symlink leads into "+toolDir)
		}
		current = next
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}

// follow returns where p really is. A missing p is fs.ErrNotExist; a dangling
// link is a different error, because writing through it would create its target.
func follow(p string) (string, error) {
	info, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
		return p, nil
	}
	target := p
	if info.Mode()&fs.ModeSymlink == 0 {
		// Windows junctions are "irregular" and EvalSymlinks does not follow them.
		link, err := os.Readlink(p)
		if err != nil {
			return p, nil //nolint:nilerr // other irregular files are not links
		}
		target = link
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("broken link %s: %v", p, err) //nolint:errorlint // must not match fs.ErrNotExist
	}
	return resolved, nil
}

// resolveRoot resolves the links in root, which need not exist yet.
func resolveRoot(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	missing := ""
	for dir := abs; ; dir = filepath.Dir(dir) {
		resolved, err := filepath.EvalSymlinks(dir)
		if err == nil {
			return filepath.Join(resolved, missing), nil
		}
		if _, lerr := os.Lstat(dir); !errors.Is(lerr, fs.ErrNotExist) || filepath.Dir(dir) == dir {
			return "", err
		}
		missing = filepath.Join(filepath.Base(dir), missing)
	}
}

// CheckMinecraft accepts exact releases from 1.20.1 on.
func CheckMinecraft(version string) error {
	bad := &Error{
		Code: CodeManifestInvalid, Message: fmt.Sprintf("unsupported Minecraft version %q", version),
		Hint: "Use an exact release, 1.20.1 or later, such as 1.21.1 or 26.1", Entries: nil, Err: nil,
	}
	parts := strings.Split(version, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return bad
	}
	var n [3]int
	for i, part := range parts {
		v, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			return bad
		}
		n[i] = int(v)
	}
	// Releases after 1.21 are numbered by year, starting with 26.1.
	if n[0] >= 26 || n[0] == 1 && (n[1] > 20 || n[1] == 20 && n[2] >= 1) {
		return nil
	}
	return bad
}

// IsMinecraftVersion reports whether version has the form of a release, however
// old: two or three numbers.
func IsMinecraftVersion(version string) bool {
	parts := strings.Split(version, ".")
	return (len(parts) == 2 || len(parts) == 3) && !slices.ContainsFunc(parts, func(part string) bool {
		return part == "" || strings.Trim(part, "0123456789") != ""
	})
}

// LoaderLine returns the leading components that a NeoForge version for the
// Minecraft version starts with: "47.1" for 1.20.1, whose NeoForge descends
// from Forge, the last two parts of a 1.x version ("21.1" for 1.21.1), and all
// three parts from 26.1 on ("26.1.0" for 26.1, "26.1.2" for 26.1.2).
func LoaderLine(minecraft string) (string, error) {
	if err := CheckMinecraft(minecraft); err != nil {
		return "", err
	}
	parts := strings.Split(minecraft, ".")
	var n [3]int
	for i, part := range parts {
		v, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			return "", badMinecraft(minecraft)
		}
		n[i] = int(v)
	}
	switch {
	case n[0] == 1 && n[1] == 20 && n[2] == 1:
		return "47.1", nil
	case n[0] == 1 && n[1] == 20:
		return "20." + strconv.Itoa(n[2]), nil
	case n[0] == 1:
		return strconv.Itoa(n[1]) + "." + strconv.Itoa(n[2]), nil
	default:
		return fmt.Sprintf("%d.%d.%d", n[0], n[1], n[2]), nil
	}
}

func badMinecraft(version string) *Error {
	return &Error{
		Code: CodeManifestInvalid, Message: fmt.Sprintf("unsupported Minecraft version %q", version),
		Hint: "Use an exact release, 1.20.1 or later, such as 1.21.1 or 26.1", Entries: nil, Err: nil,
	}
}

// CheckLoaderVersion accepts a NeoForge version of the Minecraft version's
// line, as LoaderLine names it. A "-beta" or "+..." suffix is allowed; the
// components before it must all be numbers.
func CheckLoaderVersion(minecraft, loader string) error {
	line, err := LoaderLine(minecraft)
	if err != nil {
		return err
	}
	base := loader
	if cut := strings.IndexAny(base, "-+"); cut >= 0 {
		base = base[:cut]
	}
	components := strings.Split(base, ".")
	if len(components) != strings.Count(line, ".")+2 {
		return badLoader(minecraft, loader, line)
	}
	for _, component := range components {
		if _, err := strconv.ParseUint(component, 10, 32); err != nil {
			return badLoader(minecraft, loader, line)
		}
	}
	if !strings.HasPrefix(base, line+".") {
		return badLoader(minecraft, loader, line)
	}
	return nil
}

func badLoader(minecraft, loader, line string) error {
	return &Error{
		Code:    CodeManifestInvalid,
		Message: fmt.Sprintf("NeoForge %q is not a version for Minecraft %q, which needs the %s line", loader, minecraft, line),
		Hint:    "Use a NeoForge version of the " + line + " line, such as " + line + ".1",
		Entries: nil, Err: nil,
	}
}
