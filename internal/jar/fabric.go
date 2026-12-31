package jar

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

const (
	fabricJSON = "fabric.mod.json"
	quiltJSON  = "quilt.mod.json"
)

// jsonMod is the one mod that a fabric.mod.json or quilt.mod.json declares.
type jsonMod struct {
	id, version, name string
	side              model.Side        // where the loader starts it
	provides          map[string]string // other IDs it answers to, with their versions
	jars              []string          // nested jars
	requires          map[string][]model.Requirement
}

// jsonFormats lists the metadata files that a loader reads, first found wins, or
// none for a loader that reads mods.toml.
func jsonFormats(loaderName string) []string {
	switch loaderName {
	case model.LoaderFabric:
		return []string{fabricJSON}
	case model.LoaderQuilt:
		return []string{quiltJSON, fabricJSON}
	default:
		return nil
	}
}

// declaredJSON notes the mod of a jar and returns the jars nested in it.
func (s *scan) declaredJSON(files map[string]*zip.File, name string, depth int) []string {
	i := slices.IndexFunc(s.formats, func(f string) bool { return files[f] != nil })
	if i < 0 {
		return nil
	}
	entry := files[s.formats[i]]
	data, err := readEntry(entry, s.lim.metadata)
	if err != nil {
		s.fail(name+"!"+entry.Name, err)
		return nil
	}
	parse := parseFabric
	if entry.Name == quiltJSON {
		parse = parseQuilt
	}
	m, err := parse(plainJSON(data))
	if err != nil {
		s.fail(name+"!"+entry.Name, err)
		return nil
	}
	into := s.nested
	if depth == 0 {
		into = s.own
		s.name = plainText(m.name)
	}
	s.note(into, m.id, m.version)
	// What a mod provides satisfies others, but it is not the mod itself: two
	// entries that provide the same are no conflict.
	for id, version := range m.provides {
		if id != m.id {
			s.note(s.nested, id, version)
		}
	}
	if depth == 0 {
		for id, needs := range m.requires {
			if !modIDPattern.MatchString(id) {
				continue
			}
			for _, need := range needs {
				if need.Side == model.SideBoth {
					need.Side = m.side
				}
				if need.Range = plainText(need.Range); !slices.Contains(s.requires[id], need) {
					s.requires[id] = append(s.requires[id], need)
				}
			}
		}
	}
	var inner []string
	for _, path := range m.jars {
		if files[path] == nil {
			s.fail(name+"!"+entry.Name, fmt.Errorf("listed jar %q is missing", path))
			continue
		}
		inner = append(inner, path)
	}
	slices.Sort(inner)
	return slices.Compact(inner)
}

// note keeps the newest version of a mod.
func (s *scan) note(into map[string]string, id, version string) {
	version = plainText(version)
	if known, ok := into[id]; modIDPattern.MatchString(id) && (!ok || s.rules.CompareMods(version, known) > 0) {
		into[id] = version
	}
}

// plainJSON makes JSON that the loaders accept strict: they allow line breaks
// and tabs inside texts, which many descriptions have.
func plainJSON(data []byte) []byte {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	out := make([]byte, 0, len(data))
	inText, escaped := false, false
	for _, c := range data {
		switch {
		case !inText:
			inText = c == '"'
		case escaped:
			escaped = false
		case c == '\\':
			escaped = true
		case c == '"':
			inText = false
		}
		if inText && c < ' ' {
			c = ' '
			escaped = false
		}
		out = append(out, c)
	}
	return out
}

func sideOf(environment string) model.Side {
	switch strings.ToLower(environment) {
	case "client":
		return model.SideClient
	case "server", "dedicated_server":
		return model.SideServer
	default:
		return model.SideBoth
	}
}

func parseFabric(data []byte) (jsonMod, error) {
	var doc struct {
		ID          string   `json:"id"`
		Version     string   `json:"version"`
		Name        string   `json:"name"`
		Environment string   `json:"environment"`
		Provides    []string `json:"provides"`
		Jars        []struct {
			File string `json:"file"`
		} `json:"jars"`
		Depends map[string]anyOf `json:"depends"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return jsonMod{}, fmt.Errorf("invalid JSON: %w", err)
	}
	m := jsonMod{
		id: doc.ID, version: doc.Version, name: doc.Name, side: sideOf(doc.Environment),
		provides: map[string]string{}, jars: nil, requires: map[string][]model.Requirement{},
	}
	for _, id := range doc.Provides {
		m.provides[id] = doc.Version
	}
	for _, j := range doc.Jars {
		m.jars = append(m.jars, j.File)
	}
	for id, versions := range doc.Depends {
		m.requires[id] = []model.Requirement{{Range: loader.AnyOf(versions), Side: model.SideBoth}}
	}
	return m, nil
}

// anyOf is a range or a list of ranges of which one must hold.
type anyOf []string

// UnmarshalJSON implements json.Unmarshaler.
func (a *anyOf) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*a = anyOf{one}
		return nil
	}
	return json.Unmarshal(data, (*[]string)(a))
}

func parseQuilt(data []byte) (jsonMod, error) {
	var doc struct {
		Loader struct {
			ID       string            `json:"id"`
			Version  string            `json:"version"`
			Provides []json.RawMessage `json:"provides"`
			Jars     []string          `json:"jars"`
			Depends  []json.RawMessage `json:"depends"`
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"quilt_loader"`
		Minecraft struct {
			Environment string `json:"environment"`
		} `json:"minecraft"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return jsonMod{}, fmt.Errorf("invalid JSON: %w", err)
	}
	q := doc.Loader
	m := jsonMod{
		id: q.ID, version: q.Version, name: q.Metadata.Name, side: sideOf(doc.Minecraft.Environment),
		provides: map[string]string{}, jars: q.Jars, requires: map[string][]model.Requirement{},
	}
	for _, raw := range q.Provides {
		p, err := quiltReference(raw)
		if err != nil {
			return jsonMod{}, err
		}
		if p.Version == "" {
			p.Version = q.Version
		}
		m.provides[p.ID] = p.Version
	}
	for _, raw := range q.Depends {
		if raw[0] == '[' {
			continue // any of several mods will do, which the lock cannot say
		}
		d, err := quiltReference(raw)
		if err != nil {
			return jsonMod{}, err
		}
		if d.Optional || len(d.Unless) > 0 {
			continue
		}
		ranges, err := quiltRanges(d.Versions)
		if err != nil {
			return jsonMod{}, err
		}
		for _, rng := range ranges {
			m.requires[d.ID] = append(m.requires[d.ID], model.Requirement{Range: rng, Side: sideOf(d.Environment)})
		}
	}
	return m, nil
}

// quiltMod is an element of provides or depends.
type quiltMod struct {
	ID          string          `json:"id"`
	Version     string          `json:"version"`
	Versions    json.RawMessage `json:"versions"`
	Environment string          `json:"environment"`
	Optional    bool            `json:"optional"`
	Unless      json.RawMessage `json:"unless"`
}

// quiltReference reads an object or a plain mod ID. The ID can have a Maven group
// in front.
func quiltReference(raw json.RawMessage) (quiltMod, error) {
	var m quiltMod
	if json.Unmarshal(raw, &m.ID) != nil {
		if err := json.Unmarshal(raw, &m); err != nil {
			return m, fmt.Errorf("invalid mod reference: %w", err)
		}
	}
	m.ID = m.ID[strings.LastIndexByte(m.ID, ':')+1:]
	return m, nil
}

// quiltRanges reads the versions of a dependency as ranges that must all hold.
// Constraints nested deeper than any or all of plain ranges are left out.
func quiltRanges(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return []string{""}, nil
	}
	var plain anyOf
	if json.Unmarshal(raw, &plain) == nil {
		return []string{loader.AnyOf(quiltCarets(plain))}, nil
	}
	var nested struct {
		Any []json.RawMessage `json:"any"`
		All []json.RawMessage `json:"all"`
	}
	if err := json.Unmarshal(raw, &nested); err != nil {
		return nil, fmt.Errorf("invalid versions: %w", err)
	}
	texts := func(list []json.RawMessage) ([]string, error) {
		out := make([]string, len(list))
		for i, r := range list {
			if err := json.Unmarshal(r, &out[i]); err != nil {
				return nil, errors.New("nested")
			}
		}
		return quiltCarets(out), nil
	}
	if anyRange, err := texts(nested.Any); err == nil && len(anyRange) > 0 {
		return []string{loader.AnyOf(anyRange)}, nil
	}
	if all, err := texts(nested.All); err == nil && len(all) > 0 {
		return all, nil
	}
	return []string{""}, nil
}

// quiltCarets spells out what a version without an operator means in a
// quilt.mod.json: any later one up to the next major version. In a
// fabric.mod.json it is exactly that version.
func quiltCarets(ranges []string) []string {
	out := slices.Clone(ranges)
	for i, r := range out {
		r = strings.TrimSpace(r)
		wild := strings.HasSuffix(r, ".x") || strings.HasSuffix(r, ".X") || strings.HasSuffix(r, ".*")
		if r != "" && r[0] >= '0' && r[0] <= '9' && !wild && !strings.Contains(r, " ") {
			out[i] = "^" + r
		}
	}
	return out
}
