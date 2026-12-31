package jar

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

const (
	neoForgeToml = "META-INF/neoforge.mods.toml"
	forgeToml    = "META-INF/mods.toml"
	jarJarDir    = "META-INF/jarjar/"
	jarJarMeta   = jarJarDir + "metadata.json"
)

// maxText is the longest version or range that is kept.
const maxText = 200

// limits bound the work a hostile archive can cause.
type limits struct {
	depth    int   // levels of jars inside jars
	jars     int   // nested jars in total
	jarSize  int64 // one nested jar, unpacked
	total    int64 // all nested jars, unpacked
	metadata int64 // one metadata file
}

func defaultLimits() limits {
	return limits{depth: 8, jars: 512, jarSize: 128 << 20, total: 512 << 20, metadata: 1 << 20}
}

var (
	modIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	// placeholder matches an unquoted build variable such as `version=${version}`.
	placeholder = regexp.MustCompile(`(?m)^(\s*[\w.-]+\s*=\s*)(\$\{[^}"'\n]*\})`)
	modLine     = regexp.MustCompile(`^\s*(modId|version)\s*=\s*["']([^"']*)["']`)
	// implementationLine is the version a jar's manifest gives.
	implementationLine = regexp.MustCompile(`(?mi)^Implementation-Version:[ \t]*([^\r\n]*)`)
)

// Metadata is what a jar's loader metadata says.
type Metadata struct {
	// Name is what the jar calls its first mod, or "".
	Name string
	// Mods holds the jar's own mod IDs and their versions, "" when unknown.
	Mods map[string]string
	// Nested is the same for the jars inside it; the highest version counts. It
	// is nil when not everything could be read, so that what is missing here
	// may still be there. For NeoForge the mod of a Fabric jar is listed too: a bridge
	// may load it, but it is no reason to reject the pack's loader version.
	Nested map[string]string
	// Requires holds the required dependencies by mod ID, of the outer metadata
	// only.
	Requires map[string][]model.Requirement
}

// Read reads the metadata of a jar as the loader with that name does; a jar can
// have metadata for several. A file without metadata yields none. On
// broken metadata or an exceeded limit it returns what it could read together
// with the error, which callers may downgrade to a warning.
func Read(path, loaderName string) (Metadata, error) {
	return read(path, loaderName, defaultLimits())
}

func read(path, loaderName string, lim limits) (Metadata, error) {
	none := Metadata{Name: "", Mods: nil, Nested: nil, Requires: nil}
	rules, err := loader.Get(loaderName)
	if err != nil {
		return none, err
	}
	f, err := os.Open(path) //nolint:gosec // inspecting the caller's chosen jar is the purpose
	if err != nil {
		return none, readError("cannot open "+path, err)
	}
	defer func() { _ = f.Close() }() // read-only
	info, err := f.Stat()
	if err != nil {
		return none, readError("cannot stat "+path, err)
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		return none, badJar(path+" is not a readable jar", err)
	}

	s := &scan{
		lim: lim, rules: rules, formats: jsonFormats(loaderName), name: "", own: map[string]string{}, nested: map[string]string{}, requires: map[string][]model.Requirement{},
		jars: 0, total: 0, errs: nil,
	}
	s.walk(zr, path, 0)
	// A copy of an own mod only matters when the loader would pick it.
	for id, version := range s.own {
		if rules.CompareMods(s.nested[id], version) <= 0 {
			delete(s.nested, id)
		}
	}
	out := Metadata{Name: s.name, Mods: s.own, Nested: s.nested, Requires: s.requires}
	if len(s.errs) > 0 {
		out.Nested = nil
		return out, badJar("cannot read all mod metadata of "+path, errors.Join(s.errs...))
	}
	return out, nil
}

func badJar(message string, err error) error {
	return &model.Error{Code: model.CodeIntegrity, Message: message, Hint: "download the file again or report it to its author", Entries: nil, Err: err}
}

type scan struct {
	lim      limits
	rules    loader.ModRules
	formats  []string // the JSON files the loader reads, none for mods.toml
	name     string
	own      map[string]string
	nested   map[string]string
	requires map[string][]model.Requirement
	jars     int
	total    int64
	errs     []error
}

var errLimit = errors.New("nested jar limit exceeded")

func (s *scan) walk(zr *zip.Reader, name string, depth int) {
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[f.Name] = f
	}
	var nested []string
	if len(s.formats) > 0 {
		nested = s.declaredJSON(files, name, depth)
	} else {
		s.declared(files, name, depth)
		nested = s.innerJars(files, name)
	}
	for _, inner := range nested {
		if depth >= s.lim.depth || s.jars >= s.lim.jars {
			s.fail(name, errLimit)
			return
		}
		s.jars++
		// Sizes in the zip header can lie, so the read itself is bounded.
		data, err := readEntry(files[inner], min(s.lim.jarSize, s.lim.total-s.total))
		if err != nil {
			s.fail(name+"!"+inner, err)
			continue
		}
		s.total += int64(len(data))
		child, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			s.fail(name+"!"+inner, err)
			continue
		}
		s.walk(child, name+"!"+inner, depth+1)
	}
}

func (s *scan) fail(name string, err error) {
	// A hostile jar could otherwise produce an unbounded error message.
	if len(s.errs) < 10 {
		s.errs = append(s.errs, fmt.Errorf("%q: %w", name, err))
	}
}

func (s *scan) declared(files map[string]*zip.File, name string, depth int) {
	entry, ok := files[neoForgeToml]
	if !ok {
		entry, ok = files[forgeToml]
	}
	if !ok {
		if fabric, ok := files[fabricJSON]; ok {
			s.fabric(fabric)
		}
		return
	}
	data, err := readEntry(entry, s.lim.metadata)
	if err != nil {
		s.fail(name+"!"+entry.Name, err)
		return
	}
	mods, err := parseModsToml(data)
	if err != nil {
		s.fail(name+"!"+entry.Name, err)
	}
	into := s.own
	if depth > 0 {
		into = s.nested
	}
	for _, m := range mods {
		// Unexpanded ${...} placeholders fail the pattern and are unknown.
		if !modIDPattern.MatchString(m.ID) {
			continue
		}
		if depth == 0 && s.name == "" {
			s.name = plainText(m.Name)
		}
		version := s.version(files, m.Version)
		if known, ok := into[m.ID]; !ok || s.rules.CompareMods(version, known) > 0 {
			into[m.ID] = version
		}
	}
	if depth > 0 {
		return
	}
	if err := parseRequirements(data, s.own, s.requires); err != nil {
		s.fail(name+"!"+entry.Name, err)
	}
}

// fabric notes the mod of a jar that is only made for Fabric, under the ID that
// Sinytra Connector gives it. What it says is not needed to install the jar, so
// it is skipped when it cannot be read.
func (s *scan) fabric(entry *zip.File) {
	var meta struct {
		ID       string   `json:"id"`
		Version  string   `json:"version"`
		Provides []string `json:"provides"`
	}
	data, err := readEntry(entry, s.lim.metadata)
	if err != nil || json.Unmarshal(data, &meta) != nil {
		return
	}
	for _, id := range append(meta.Provides, meta.ID) {
		id = strings.ReplaceAll(id, "-", "_")
		version := plainText(meta.Version)
		if known, ok := s.nested[id]; modIDPattern.MatchString(id) && (!ok || s.rules.CompareMods(version, known) > 0) {
			s.nested[id] = version
		}
	}
}

// version expands the one placeholder the loader fills in, from the manifest of
// the same jar. A version that cannot be told is "".
func (s *scan) version(files map[string]*zip.File, version string) string {
	const jarVersion = "${file.jarVersion}"
	if strings.Contains(version, jarVersion) {
		implementation := ""
		if entry, ok := files["META-INF/MANIFEST.MF"]; ok {
			if data, err := readEntry(entry, s.lim.metadata); err == nil {
				if match := implementationLine.FindSubmatch(data); match != nil {
					implementation = string(match[1])
				}
			}
		}
		if implementation == "" {
			return ""
		}
		version = strings.ReplaceAll(version, jarVersion, implementation)
	}
	return plainText(version)
}

// plainText returns a version or range fit for the lock, or "" for one that is
// a placeholder, absurdly long or not printable.
func plainText(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > maxText || strings.Contains(text, "${") || !utf8.ValidString(text) || strings.ContainsFunc(text, unicode.IsControl) {
		return ""
	}
	return text
}

// innerJars lists the nested jars named by JarJar metadata plus any others in
// its folder.
func (s *scan) innerJars(files map[string]*zip.File, name string) []string {
	found := map[string]bool{}
	for path := range files {
		if strings.HasPrefix(path, jarJarDir) && strings.HasSuffix(path, ".jar") {
			found[path] = true
		}
	}
	if entry, ok := files[jarJarMeta]; ok {
		var meta struct {
			Jars []struct {
				Path string `json:"path"`
			} `json:"jars"`
		}
		data, err := readEntry(entry, s.lim.metadata)
		if err == nil {
			err = json.Unmarshal(data, &meta)
		}
		if err != nil {
			s.fail(name+"!"+jarJarMeta, err)
		}
		for _, j := range meta.Jars {
			if _, ok := files[j.Path]; ok {
				found[j.Path] = true
			} else if err == nil {
				s.fail(name+"!"+jarJarMeta, fmt.Errorf("listed jar %q is missing", j.Path))
			}
		}
	}
	return slices.Sorted(maps.Keys(found))
}

func readEntry(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }() // read-only
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("unpacks to more than %d bytes", limit)
	}
	return data, nil
}

// declaredMod is one [[mods]] table.
type declaredMod struct {
	ID      string `toml:"modId"`
	Name    string `toml:"displayName"`
	Version string `toml:"version"`
}

func parseModsToml(data []byte) ([]declaredMod, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var doc struct {
		Mods []declaredMod `toml:"mods"`
	}
	err := toml.Unmarshal(placeholder.ReplaceAll(data, []byte(`$1"$2"`)), &doc)
	if err != nil {
		// Loaders accept some files that strict TOML rejects; the [[mods]]
		// tables are simple enough to read line by line.
		if mods := scanMods(data); len(mods) > 0 {
			return mods, nil
		}
		return nil, fmt.Errorf("invalid TOML: %w", err)
	}
	return doc.Mods, nil
}

func scanMods(data []byte) []declaredMod {
	var mods []declaredMod
	inMods := false
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") {
			// Dependency tables also have modId keys and must not count.
			if inMods = strings.HasPrefix(line, "[[mods]]"); inMods {
				mods = append(mods, declaredMod{ID: "", Version: ""})
			}
			continue
		}
		match := modLine.FindStringSubmatch(line)
		if !inMods || match == nil {
			continue
		}
		if last := &mods[len(mods)-1]; match[1] == "modId" {
			last.ID = match[2]
		} else {
			last.Version = match[2]
		}
	}
	return slices.DeleteFunc(mods, func(m declaredMod) bool { return m.ID == "" })
}
