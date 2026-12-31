// Package gameopts reads and combines Minecraft's options.txt files. It works on
// bytes only: no files and no network.
package gameopts

import (
	"bytes"
	"path"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// Filename is the path of the options in the game folder.
const Filename = "options.txt"

// MaxSize is the largest options file that is combined with another. A real one
// has some hundred short lines.
const MaxSize = 4 << 20

// WarnNoVersion says that the game would ignore the options.
const WarnNoVersion model.Code = "options_no_version"

// VersionHint tells how to get the missing line.
const VersionHint = "add the version line of an options.txt that this Minecraft version wrote"

const (
	versionKey = "version"
	keyPrefix  = "key_"
)

// private holds the keys that belong to one player or computer. They are never
// captured into a pack.
var private = map[string]bool{
	"fullscreenResolution": true, "glDebugVerbosity": true, "joinedFirstServer": true, "lastServer": true,
	"onboardAccessibility": true, "overrideHeight": true, "overrideWidth": true, "preferDXGIPresent": true,
	"preferredGraphicsBackend": true,
	"skipMultiplayerWarning":   true, "soundDevice": true, "telemetryOptInExtra": true, "tutorialStep": true,
}

// line is one line without its end. key is "" when it holds no option.
type line struct {
	text  string
	key   string
	value string
}

func parse(data []byte) []line {
	var out []line
	for text := range strings.Lines(string(data)) {
		text = strings.TrimRight(text, "\r\n")
		if text == "" {
			continue
		}
		key, value, ok := strings.Cut(text, ":")
		if !ok {
			key = ""
		}
		out = append(out, line{text: text, key: key, value: value})
	}
	return out
}

// last maps each key to its last line, which is the one the game uses.
func last(lines []line) map[string]line {
	out := make(map[string]line, len(lines))
	for _, l := range lines {
		if l.key != "" {
			out[l.key] = l
		}
	}
	return out
}

func render(lines []line) []byte {
	var b bytes.Buffer
	for _, l := range lines {
		b.WriteString(l.text)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

func isBinding(key string) bool { return strings.HasPrefix(key, keyPrefix) }

// NoVersion reports whether the game would ignore the file: without a version it
// converts the key bindings as if they were from before 1.13, and fails.
func NoVersion(data []byte) bool {
	lines := parse(data)
	if _, ok := last(lines)[versionKey]; ok {
		return false
	}
	for _, l := range lines {
		if isBinding(l.key) {
			return true
		}
	}
	return false
}

// Merge appends the options of the pack that the player's file lacks. What the
// player has stays byte for byte. When the files are for different versions, only
// key bindings are added, since the game would not convert the other values.
func Merge(player, pack []byte) []byte {
	// The game reads UTF-8; appending to anything else would break it.
	if bytes.IndexByte(player, 0) >= 0 || bytes.IndexByte(pack, 0) >= 0 {
		return player
	}
	have, wanted := last(parse(player)), last(parse(pack))
	mine, versioned := have[versionKey]
	theirs, packVersioned := wanted[versionKey]
	eol := "\n"
	if bytes.Contains(player, []byte("\r\n")) {
		eol = "\r\n"
	}
	var added strings.Builder
	done := map[string]bool{}
	for _, l := range parse(pack) {
		if _, ok := have[l.key]; ok || l.key == "" || done[l.key] {
			continue
		}
		switch {
		case isBinding(l.key):
			// Without any version, a binding makes the game drop the file.
			if !versioned && !packVersioned {
				continue
			}
		case versioned && packVersioned && strings.TrimSpace(mine.value) != strings.TrimSpace(theirs.value):
			continue
		}
		done[l.key] = true
		added.WriteString(wanted[l.key].text + eol)
	}
	if added.Len() == 0 {
		return player
	}
	out := bytes.Clone(player)
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, eol...)
	}
	return append(out, added.String()...)
}

// Captured is what a game's options give a pack.
type Captured struct {
	Content []byte
	// Changed is false when the pack already has all of it. A new version alone
	// is no change.
	Changed bool
	// Unmatched lists the patterns that no option matches.
	Unmatched []string
}

// Capture takes options from the game for a pack. A pack that has a file keeps
// its choice of keys, and gets their values from the game. Without one, pack is
// nil and every option is taken but the private ones. Patterns are globs over the
// keys: they add to the file of a pack, and limit what a new file gets.
func Capture(game, pack []byte, patterns []string) (Captured, error) {
	out := Captured{Content: nil, Changed: pack == nil, Unmatched: nil}
	hits := make([]bool, len(patterns))
	matches := func(key string) (bool, error) {
		found := false
		for i, p := range patterns {
			ok, err := matchKey(p, key)
			if err != nil {
				return false, err
			}
			if ok {
				hits[i], found = true, true
			}
		}
		return found, nil
	}
	lines := parse(game)
	values, listed := last(lines), last(parse(pack))
	var result []line
	version, hasVersion := values[versionKey]
	if _, ok := listed[versionKey]; hasVersion && !ok {
		result = append(result, version)
		out.Changed = out.Changed || NoVersion(pack)
	}
	for _, l := range parse(pack) {
		if now, ok := values[l.key]; ok && l.key != "" {
			out.Changed = out.Changed || l.key != versionKey && now.value != l.value
			l = now
		}
		result = append(result, l)
	}
	done := map[string]bool{versionKey: true}
	for _, l := range lines {
		if l.key == "" || done[l.key] || private[l.key] {
			continue
		}
		done[l.key] = true
		wanted, err := matches(l.key)
		if err != nil {
			return out, err
		}
		if _, ok := listed[l.key]; ok || !wanted && (pack != nil || len(patterns) > 0) {
			continue
		}
		out.Changed = true
		result = append(result, values[l.key])
	}
	for i, hit := range hits {
		if !hit {
			out.Unmatched = append(out.Unmatched, patterns[i])
		}
	}
	out.Content = render(result)
	return out, nil
}

// matchKey is path.Match without its special case for slashes, which a key may
// contain.
func matchKey(pattern, key string) (bool, error) {
	flat := strings.NewReplacer("/", "\x00")
	return path.Match(flat.Replace(pattern), flat.Replace(key))
}

// CheckPattern reports a pattern that Capture cannot use.
func CheckPattern(pattern string) error {
	_, err := matchKey(pattern, "")
	return err
}

// Split separates the key bindings from the other options, as the mod Default
// Options stores them.
func Split(data []byte) (settings, bindings []byte) {
	var other, keys []line
	for _, l := range parse(data) {
		if isBinding(l.key) {
			keys = append(keys, l)
		} else {
			other = append(other, l)
		}
	}
	return render(other), render(keys)
}
