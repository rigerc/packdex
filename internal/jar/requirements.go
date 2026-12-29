package jar

import (
	"archive/zip"
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// Requirements returns the version ranges of the required dependencies that
// a jar's loader metadata declares, keyed by the dependency's mod ID. A
// required dependency without a range, an optional, incompatible or embedded
// one, and a range that carries an unexpanded `${...}` placeholder are left
// out: none of them says anything checkable. Only the outer metadata is
// read, not nested jars. On broken metadata it returns what it could read
// together with the error, which callers may downgrade to a warning.
func Requirements(path string) (map[string][]string, error) {
	f, err := os.Open(path) //nolint:gosec // inspecting the caller's chosen jar is the purpose
	if err != nil {
		return nil, readError("cannot open "+path, err)
	}
	defer func() { _ = f.Close() }() // read-only
	info, err := f.Stat()
	if err != nil {
		return nil, readError("cannot stat "+path, err)
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, badJar(path+" is not a readable jar", err)
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, entry := range zr.File {
		files[entry.Name] = entry
	}
	out := map[string][]string{}
	var errs []error
	for _, name := range []string{neoForgeToml, forgeToml} {
		entry, ok := files[name]
		if !ok {
			continue
		}
		data, err := readEntry(entry, defaultLimits().metadata)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s!%s: %w", name, entry.Name, err))
			continue
		}
		if err := parseRequirements(data, out); err != nil {
			errs = append(errs, fmt.Errorf("%s!%s: %w", name, entry.Name, err))
			continue
		}
	}
	if len(errs) > 0 {
		return out, badJar("cannot read all mod metadata of "+path, errors.Join(errs...))
	}
	return out, nil
}

// parseRequirements collects the required dependencies of one metadata file
// into out. It reads the subset of the loader's TOML that matters, line by
// line, the way loaders accept it: the two-level NeoForge form
// `[[dependencies.<owner>]]` with `type`, and the Forge form `[[dependencies]]`
// with `mandatory`.
func parseRequirements(data []byte, out map[string][]string) error {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(make([]byte, 0, 64*1024), int(defaultLimits().metadata))
	inDeps, legacy := false, false
	var modID, versionRange, depType, mandatory string
	flush := func() {
		if !inDeps {
			return
		}
		switch {
		case legacy:
			if strings.EqualFold(mandatory, "false") {
				return
			}
		case strings.ToLower(depType) != "" && !strings.EqualFold(depType, "required"):
			return
		}
		if modID == "" || versionRange == "" || strings.Contains(versionRange, "${") {
			return
		}
		if !slices.Contains(out[modID], versionRange) {
			out[modID] = append(out[modID], versionRange)
		}
	}
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			flush()
			inDeps, legacy, modID, versionRange, depType, mandatory = false, false, "", "", "", ""
			inner := strings.Trim(line, "[] \t")
			inner = strings.Trim(inner, "\"'")
			if lower := strings.ToLower(inner); lower == "dependencies" {
				inDeps, legacy = true, true
			} else if head, _, _ := strings.Cut(lower, "."); head == "dependencies" {
				inDeps = true
			}
			continue
		}
		if !inDeps {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, "\"") || strings.HasPrefix(value, "'") {
			inner, _, found := strings.Cut(value[1:], value[:1])
			if !found {
				continue
			}
			value = inner
		} else if comment := strings.IndexByte(value, '#'); comment >= 0 {
			value = value[:comment]
		}
		switch key {
		case "modid":
			modID = value
		case "versionrange", "versionrangerequired":
			versionRange = value
		case "type":
			depType = value
		case "mandatory":
			mandatory = value
		}
	}
	flush()
	// A line longer than the limit, or a read failure, means the metadata
	// was not read in full: the ranges parsed so far are incomplete.
	return lines.Err()
}
