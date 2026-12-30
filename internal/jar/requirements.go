package jar

import (
	"bufio"
	"bytes"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// parseRequirements collects the required dependencies of one metadata file
// into out, by the dependency's mod ID. Optional, incompatible and embedded ones
// are left out, and so are those of an owner that is not one of the file's mods,
// which the loader ignores. A range that carries an unexpanded `${...}`
// placeholder says nothing and is left empty. It reads the subset of the loader's TOML that matters, line by
// line, the way loaders accept it: `[[dependencies.<owner>]]` or
// `[[dependencies]]`, with NeoForge's `type` or, without one, the older
// `mandatory`.
func parseRequirements(data []byte, mods map[string]string, out map[string][]model.Requirement) error {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(make([]byte, 0, 64*1024), int(defaultLimits().metadata))
	inDeps := false
	var modID, versionRange, depType, mandatory, side string
	flush := func() {
		if !inDeps {
			return
		}
		switch {
		case depType != "" && !strings.EqualFold(depType, "required"):
			return
		case depType == "" && strings.EqualFold(strings.TrimSpace(mandatory), "false"):
			return
		}
		if !modIDPattern.MatchString(modID) {
			return
		}
		need := model.Requirement{Range: plainText(versionRange), Side: model.SideBoth}
		switch strings.ToLower(strings.TrimSpace(side)) {
		case "client":
			need.Side = model.SideClient
		case "server":
			need.Side = model.SideServer
		}
		if !slices.Contains(out[modID], need) {
			out[modID] = append(out[modID], need)
		}
	}
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			flush()
			modID, versionRange, depType, mandatory, side = "", "", "", "", ""
			inner := strings.Trim(headerWithoutComment(line), "[] \t")
			inner = strings.Trim(inner, "\"'")
			head, owner, _ := strings.Cut(inner, ".")
			inDeps = strings.EqualFold(strings.TrimSpace(head), "dependencies") && ownedBy(strings.Trim(owner, "\"' \t"), mods)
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
		case "side":
			side = value
		}
	}
	flush()
	// A line longer than the limit, or a read failure, means the metadata
	// was not read in full: the ranges parsed so far are incomplete.
	return lines.Err()
}

// headerWithoutComment drops a trailing `# comment` from a table header, as in
// `[[dependencies.main]] #optional`, which the MDK template writes. A `#` inside
// quotes belongs to the name.
func headerWithoutComment(line string) string {
	var quote rune
	for i, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '#':
			return strings.TrimSpace(line[:i])
		}
	}
	return line
}

// ownedBy reports whether dependencies of owner count. A file whose owner or
// mods cannot be told gets the benefit of the doubt.
func ownedBy(owner string, mods map[string]string) bool {
	if owner == "" || len(mods) == 0 || strings.Contains(owner, "${") {
		return true
	}
	_, ok := mods[owner]
	return ok
}
