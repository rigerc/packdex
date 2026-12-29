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

	"github.com/pelletier/go-toml/v2"

	"github.com/rigerc/packdex/internal/model"
)

const (
	neoForgeToml = "META-INF/neoforge.mods.toml"
	forgeToml    = "META-INF/mods.toml"
	jarJarDir    = "META-INF/jarjar/"
	jarJarMeta   = jarJarDir + "metadata.json"
)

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
	modIDLine   = regexp.MustCompile(`^\s*modId\s*=\s*["']([^"']*)["']`)
)

// ModIDs returns the sorted mod IDs a jar declares, separating its own from
// those of nested jars. A file without metadata yields none. On broken metadata
// or an exceeded limit it returns what it could read together with the error,
// which callers may downgrade to a warning.
func ModIDs(path string) (own, nested []string, err error) {
	return modIDs(path, defaultLimits())
}

func modIDs(path string, lim limits) (own, nested []string, err error) {
	f, err := os.Open(path) //nolint:gosec // inspecting the caller's chosen jar is the purpose
	if err != nil {
		return nil, nil, readError("cannot open "+path, err)
	}
	defer func() { _ = f.Close() }() // read-only
	info, err := f.Stat()
	if err != nil {
		return nil, nil, readError("cannot stat "+path, err)
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, nil, badJar(path+" is not a readable jar", err)
	}

	s := &scan{lim: lim, own: map[string]bool{}, nested: map[string]bool{}, jars: 0, total: 0, errs: nil}
	s.walk(zr, path, 0)
	for id := range s.own {
		delete(s.nested, id)
	}
	own = slices.Sorted(maps.Keys(s.own))
	nested = slices.Sorted(maps.Keys(s.nested))
	if len(s.errs) > 0 {
		return own, nested, badJar("cannot read all mod metadata of "+path, errors.Join(s.errs...))
	}
	return own, nested, nil
}

func badJar(message string, err error) error {
	return &model.Error{Code: model.CodeIntegrity, Message: message, Hint: "download the file again or report it to its author", Entries: nil, Err: err}
}

type scan struct {
	lim    limits
	own    map[string]bool
	nested map[string]bool
	jars   int
	total  int64
	errs   []error
}

var errLimit = errors.New("nested jar limit exceeded")

func (s *scan) walk(zr *zip.Reader, name string, depth int) {
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[f.Name] = f
	}
	s.declared(files, name, depth)
	for _, inner := range s.innerJars(files, name) {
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
		return
	}
	data, err := readEntry(entry, s.lim.metadata)
	if err != nil {
		s.fail(name+"!"+entry.Name, err)
		return
	}
	ids, err := parseModsToml(data)
	if err != nil {
		s.fail(name+"!"+entry.Name, err)
		return
	}
	into := s.own
	if depth > 0 {
		into = s.nested
	}
	for _, id := range ids {
		// Unexpanded ${...} placeholders fail the pattern and are unknown.
		if modIDPattern.MatchString(id) {
			into[id] = true
		}
	}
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

func parseModsToml(data []byte) ([]string, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var doc struct {
		Mods []struct {
			ModID string `toml:"modId"`
		} `toml:"mods"`
	}
	err := toml.Unmarshal(placeholder.ReplaceAll(data, []byte(`$1"$2"`)), &doc)
	if err != nil {
		// Loaders accept some files that strict TOML rejects; the [[mods]]
		// tables are simple enough to read line by line.
		if ids := scanModIDs(data); len(ids) > 0 {
			return ids, nil
		}
		return nil, fmt.Errorf("invalid TOML: %w", err)
	}
	ids := make([]string, 0, len(doc.Mods))
	for _, m := range doc.Mods {
		ids = append(ids, m.ModID)
	}
	return ids, nil
}

func scanModIDs(data []byte) []string {
	var ids []string
	inMods := false
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") {
			// Dependency tables also have modId keys and must not count.
			inMods = strings.HasPrefix(line, "[[mods]]")
			continue
		}
		if match := modIDLine.FindStringSubmatch(line); inMods && match != nil {
			ids = append(ids, match[1])
		}
	}
	return ids
}
