package server

import (
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

const (
	crashDir    = "crash-reports"
	crashLimit  = 1 << 20 // bytes of a report that are read
	maxReasons  = 20
	maxTextRune = 500 // of a reason or a tail line
)

// Names outside this set are ignored: the path is printed, and mods write here.
var crashName = regexp.MustCompile(`^crash-[0-9A-Za-z._-]{1,100}\.txt$`)

// stamp tells a report from an earlier one of the same name.
type stamp struct {
	modified time.Time
	size     int64
}

// crashReports lists the regular report files in dir, keyed by path relative to it.
func crashReports(dir string) map[string]stamp {
	found := map[string]stamp{}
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

// newReport is the newest report that was not there, as it is now, in before.
func newReport(dir string, before map[string]stamp) string {
	best := ""
	var newest time.Time
	for name, now := range crashReports(dir) {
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

// readReport reads the start of a report without following a link.
func readReport(dir, name string) string {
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

// failureReader finds in the console why Fabric Loader refused to start, since
// it writes no crash report. The exception's text has a few titles, each with a
// list; the last list has the details. The titles are in the user's language, so
// only the form counts.
type failureReader struct {
	inside  bool // in the exception's text
	last    bool // the line before was an item of the list
	reasons []string
}

func (f *failureReader) read(line string) {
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

// quiltFailures finds the errors in a report of Quilt Loader: blocks that begin
// with a line such as "-- Error 1 --", then the message.
func quiltFailures(lines []string) []string {
	var reasons []string
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "---- Quilt Loader:") {
		return nil
	}
	wanted := false
	for _, line := range lines {
		text := cleanText(line)
		switch {
		case strings.HasPrefix(text, "-- "):
			wanted = strings.HasPrefix(text, "-- Error ")
		case wanted && text != "" && len(reasons) < maxReasons:
			reasons, wanted = append(reasons, clip(text)), false
		}
	}
	return reasons
}

// crashReasons finds what a report blames: the loader's loading failures, or else
// the description and exception of an ordinary crash.
func crashReasons(report string) []string {
	lines := strings.Split(report, "\n")
	if failures := loadingFailures(lines); len(failures) > 0 {
		return failures
	}
	if failures := quiltFailures(lines); len(failures) > 0 {
		return failures
	}
	for i, line := range lines {
		description, ok := strings.CutPrefix(line, "Description:")
		if !ok {
			continue
		}
		reason := cleanText(description)
		for _, next := range lines[i+1:] {
			if exception := cleanText(next); exception != "" {
				reason = clip(reason + ": " + exception)
				break
			}
		}
		if reason == "" {
			return nil
		}
		return []string{reason}
	}
	return nil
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
		parts := []string{cleanText(message)}
		// Continuation lines are indented further than the line they continue.
		for ; i+1 < len(lines); i++ {
			next := strings.TrimLeft(lines[i+1], " \t")
			if len(lines[i+1])-len(next) <= indent {
				break
			}
			if part := cleanText(next); part != "" && len(parts) < 8 {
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

// cleanText makes text written by a mod safe to print: no escape sequences,
// control or invisible formatting characters, and not too long.
func cleanText(s string) string {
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
	return clip(strings.TrimSpace(s))
}

func clip(s string) string {
	runes := 0
	for i := range s {
		if runes == maxTextRune {
			return s[:i]
		}
		runes++
	}
	return s
}
