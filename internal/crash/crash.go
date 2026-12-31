// Package crash finds and reads Minecraft's crash reports, and what a loader
// prints when it refuses to start, and extracts the reasons. Mods write this
// text, so it is not trusted.
package crash

import (
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

const (
	crashDir    = "crash-reports"
	crashLimit  = 1 << 20 // bytes of a report that are read
	maxReasons  = 20
	maxSuspects = 5
	// MaxText is the most characters that CleanText keeps.
	MaxText = 500
)

// Names outside this set are ignored: the path is printed, and mods write here.
var crashName = regexp.MustCompile(`^crash-[0-9A-Za-z._-]{1,100}\.txt$`)

// stamp tells a report from an earlier one of the same name.
type stamp struct {
	modified time.Time
	size     int64
}

// Reports are the report files of a game folder at one moment, keyed by path
// relative to it, with forward slashes.
type Reports map[string]stamp

// List lists the regular report files of the game folder dir.
func List(dir string) Reports {
	found := Reports{}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return found
	}
	defer func() { _ = root.Close() }()
	if info, err := root.Lstat(crashDir); err != nil || !info.IsDir() {
		return found
	}
	entries, err := fs.ReadDir(root.FS(), crashDir)
	if err != nil {
		return found
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err == nil && info.Mode().IsRegular() && crashName.MatchString(entry.Name()) {
			found[path.Join(crashDir, entry.Name())] = stamp{modified: info.ModTime(), size: info.Size()}
		}
	}
	return found
}

// Newest is the newest report that was not there, as it is now, in before, and
// "" when there is none.
func Newest(dir string, before Reports) string {
	best := ""
	var newest time.Time
	for name, now := range List(dir) {
		old, known := before[name]
		if known && old.size == now.size && old.modified.Equal(now.modified) {
			continue
		}
		if best == "" || now.modified.After(newest) || now.modified.Equal(newest) && name > best {
			best, newest = name, now.modified
		}
	}
	return best
}

// NewestSince is the newest report written at since or later, and "" when there
// is none.
func NewestSince(dir string, since time.Time) string {
	before := List(dir)
	for name, report := range before {
		if !report.modified.Before(since) {
			delete(before, name)
		}
	}
	return Newest(dir, before)
}

// Read reads the start of a report without following a link. It returns "" for
// a report that it cannot read safely.
func Read(dir, name string) string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ""
	}
	defer func() { _ = root.Close() }()
	listed, err := root.Lstat(name)
	if err != nil || !listed.Mode().IsRegular() {
		return ""
	}
	f, err := root.Open(name)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	// It may have been swapped for a link since it was listed.
	if opened, err := f.Stat(); err != nil || !os.SameFile(listed, opened) {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(f, crashLimit))
	if err != nil {
		return ""
	}
	return string(data)
}

// FailureReader finds in the console why Fabric Loader refused to start, since
// it writes no crash report. The exception's text has a few titles, each with a
// list; the last list has the details. The titles are in the user's language, so
// only the form counts. The zero value is ready to use.
type FailureReader struct {
	inside  bool // in the exception's text
	last    bool // the line before was an item of the list
	reasons []string
}

// Read looks at the next console line, without colour codes.
func (f *FailureReader) Read(line string) {
	if strings.HasPrefix(line, "net.fabricmc.loader.impl.FormattedException: ") {
		f.inside, f.last, f.reasons = true, false, nil
		return
	}
	if !f.inside {
		return
	}
	item, ok := strings.CutPrefix(line, "- ")
	switch {
	case strings.HasPrefix(line, "at "):
		f.inside = false
	case !ok:
		f.last = false
	default:
		if !f.last {
			f.reasons = nil
		}
		f.last = true
		if len(f.reasons) < maxReasons {
			f.reasons = append(f.reasons, clip(item))
		}
	}
}

// Reasons are the failure messages read so far, at most 20.
func (f *FailureReader) Reasons() []string {
	return f.reasons
}

// quiltFailures finds the errors in a report of Quilt Loader: blocks that begin
// with a line such as "-- Error 1 --", then the message.
func quiltFailures(lines []string) []string {
	var reasons []string
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "---- Quilt Loader:") {
		return nil
	}
	wanted := false
	for _, line := range lines {
		text := CleanText(line)
		switch {
		case strings.HasPrefix(text, "-- "):
			wanted = strings.HasPrefix(text, "-- Error ")
		case wanted && text != "" && len(reasons) < maxReasons:
			reasons, wanted = append(reasons, clip(text)), false
		}
	}
	return reasons
}

// Reasons finds what a report blames: the loader's loading failures, or else
// the description and exception of an ordinary crash, and the suspected mods
// that the report names. There are at most 20.
func Reasons(report string) []string {
	lines := strings.Split(report, "\n")
	var reasons []string
	if failures := loadingFailures(lines); len(failures) > 0 {
		reasons = failures
	} else if failures := quiltFailures(lines); len(failures) > 0 {
		reasons = failures
	} else {
		for i, line := range lines {
			description, ok := strings.CutPrefix(line, "Description:")
			if !ok {
				continue
			}
			reason := CleanText(description)
			for _, next := range lines[i+1:] {
				if exception := CleanText(next); exception != "" {
					reason = clip(reason + ": " + exception)
					break
				}
			}
			if reason != "" {
				reasons = []string{reason}
			}
			break
		}
	}
	for _, mod := range SuspectedMods(report) {
		if len(reasons) >= maxReasons {
			break
		}
		entry := "Suspected mod: " + mod
		if !slices.Contains(reasons, entry) {
			reasons = append(reasons, entry)
		}
	}
	return reasons
}

func loadingFailures(lines []string) []string {
	var reasons []string
	seen := map[string]bool{}
	for i := 0; i < len(lines) && len(reasons) < maxReasons; i++ {
		text := strings.TrimLeft(lines[i], " \t")
		message, ok := cutFold(text, "Failure message:")
		if !ok {
			continue
		}
		indent := len(lines[i]) - len(text)
		parts := []string{CleanText(message)}
		// Continuation lines are indented further than the line they continue.
		for ; i+1 < len(lines); i++ {
			next := strings.TrimLeft(lines[i+1], " \t")
			if len(lines[i+1])-len(next) <= indent {
				break
			}
			if part := CleanText(next); part != "" && len(parts) < 8 {
				parts = append(parts, part)
			}
		}
		reason := clip(strings.TrimSpace(strings.Join(parts, "; ")))
		if reason != "" && !seen[reason] {
			seen[reason] = true
			reasons = append(reasons, reason)
		}
	}
	return reasons
}

func cutFold(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return "", false
	}
	return s[len(prefix):], true
}

// CleanText makes text written by a mod safe to print: no escape sequences,
// control or invisible formatting characters, and at most MaxText characters.
func CleanText(s string) string { return clip(cleanLine(s)) }

// cleanLine is CleanText without the length limit, for reading a whole line.
func cleanLine(s string) string {
	s = ansi.Strip(strings.ToValidUTF8(s, ""))
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func clip(s string) string {
	runes := 0
	for i := range s {
		if runes == MaxText {
			return s[:i]
		}
		runes++
	}
	return s
}
