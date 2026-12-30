package manifest

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

type rawManifest struct {
	Format    any      `toml:"format"`
	Name      string   `toml:"name"`
	Version   string   `toml:"version"`
	Summary   string   `toml:"summary"`
	Authors   []string `toml:"authors"`
	License   string   `toml:"license"`
	Minecraft string   `toml:"minecraft"`
	Accept    []string `toml:"accept_minecraft"`
	Loader    struct {
		Name    string `toml:"name"`
		Version string `toml:"version"`
	} `toml:"loader"`
	Targets            []model.Source `toml:"targets"`
	ServerModsOnClient bool           `toml:"server_mods_on_client"`
	Sources            struct {
		Prefer []model.Source `toml:"prefer"`
	} `toml:"sources"`
	Java          model.JavaTables    `toml:"java"`
	Mods          map[string]rawEntry `toml:"mods"`
	ResourcePacks map[string]rawEntry `toml:"resourcepacks"`
	Shaders       map[string]rawEntry `toml:"shaders"`
}

type rawEntry struct {
	Source             string   `toml:"source"`
	Modrinth           string   `toml:"modrinth"`
	CurseForge         any      `toml:"curseforge"`
	Repo               string   `toml:"repo"`
	Tag                string   `toml:"tag"`
	Asset              string   `toml:"asset"`
	URL                string   `toml:"url"`
	SHA512             string   `toml:"sha512"`
	Path               string   `toml:"path"`
	Pin                string   `toml:"pin"`
	Channel            string   `toml:"channel"`
	IgnoreDependencies []string `toml:"ignore_dependencies"`
	Side               string   `toml:"side"`
	Optional           bool     `toml:"optional"`
	Default            *bool    `toml:"default"`
	Redistribute       *bool    `toml:"redistribute"`
}

func decodeError(err error) error {
	message := Filename
	var de *toml.DecodeError
	if errors.As(err, &de) {
		line, _ := de.Position()
		message += " line " + strconv.Itoa(line)
		if key := de.Key(); len(key) > 0 {
			message += ": " + strings.Join(key, ".")
		}
	}
	// Only the message: go-toml's long form quotes source lines, which may hold URLs.
	return invalid(message+": "+strings.TrimPrefix(err.Error(), "toml: "), nil)
}

// holdsCredential reports whether an unknown field is one of packdex's own
// credentials, put in the wrong file.
func holdsCredential(path []string) bool {
	return slices.ContainsFunc(path, func(name string) bool {
		return slices.Contains([]string{"credentials", "curseforge_api_key", "modrinth_token", "moddex_token", "github_token"}, strings.ToLower(name))
	})
}

// Parse strictly decodes and validates a manifest.
func Parse(data []byte) (*Manifest, error) {
	if !utf8.Valid(data) {
		return nil, invalid(Filename+" is not valid UTF-8", nil)
	}
	// The format comes first: a newer one may have fields this version rejects.
	var head struct {
		Format any `toml:"format"`
	}
	if err := toml.Unmarshal(data, &head); err != nil {
		return nil, decodeError(err)
	}
	if n, ok := head.Format.(int64); ok && n > FormatJava {
		return nil, &model.Error{
			Code: model.CodeFormatTooNew, Message: fmt.Sprintf("%s has format %d; this packdex reads format %d", Filename, n, FormatJava),
			Hint: "Upgrade packdex", Entries: nil, Err: nil,
		}
	}
	var raw rawManifest
	if err := toml.Unmarshal(data, &raw); err != nil {
		return nil, decodeError(err)
	}
	items, err := index(data)
	if err != nil {
		return nil, decodeError(err)
	}
	c := checker{lines: map[string]int{}}
	for _, it := range items {
		line := lineNumber(data, it.keyStart)
		// Implicit parent tables count as present too.
		for n := 1; n <= len(it.path); n++ {
			path := strings.Join(it.path[:n], "\x00")
			if _, ok := c.lines[path]; !ok {
				c.lines[path] = line
			}
		}
		if !knownPath(it.path) {
			if holdsCredential(it.path) {
				return nil, &model.Error{
					Code: model.CodeManifestInvalid, Message: fmt.Sprintf("%s line %d: a pack must not hold credentials", Filename, line),
					Hint:    "Remove it and run packdex config set. If the file was committed or shared, replace the credential at its service",
					Entries: nil, Err: nil,
				}
			}
			return nil, c.fail(it.path, "unknown field")
		}
		if it.array {
			return nil, c.fail(it.path, "[[...]] tables are not used in this file")
		}
	}
	return c.manifest(raw)
}

func (c checker) manifest(raw rawManifest) (*Manifest, error) {
	format, ok := raw.Format.(int64)
	if !ok || format < Format || format > FormatJava {
		return nil, c.fail([]string{"format"}, "must be 1, 2 or 3")
	}
	for _, f := range []struct {
		name, value string
		lo, hi      int
	}{{"name", raw.Name, 1, 100}, {"version", raw.Version, 1, 64}, {"summary", raw.Summary, 0, 256}} {
		if n := utf8.RuneCountInString(f.value); n < f.lo || n > f.hi {
			return nil, c.fail([]string{f.name}, fmt.Sprintf("must be %d to %d characters", f.lo, f.hi))
		}
	}
	if slices.Contains(raw.Authors, "") {
		return nil, c.fail([]string{"authors"}, "an author cannot be empty")
	}
	if err := model.CheckMinecraft(raw.Minecraft); err != nil {
		return nil, c.fail([]string{"minecraft"}, err.Error())
	}
	if !loader.Valid(raw.Loader.Name) {
		return nil, c.fail([]string{"loader", "name"}, "must be "+loader.Names())
	}
	if raw.Loader.Version == "" {
		return nil, c.fail([]string{"loader", "version"}, "is required")
	}
	if err := loader.CheckLine(raw.Loader.Name, raw.Minecraft, raw.Loader.Version); err != nil {
		return nil, c.fail([]string{"loader", "version"}, err.Error())
	}
	if err := c.accept(format, raw); err != nil {
		return nil, err
	}
	targets, err := c.platforms(raw.Targets, "targets")
	if err != nil {
		return nil, err
	}
	prefer, err := c.platforms(raw.Sources.Prefer, "sources", "prefer")
	if err != nil {
		return nil, err
	}
	java, err := c.java(format, raw.Java)
	if err != nil {
		return nil, err
	}
	m := &Manifest{
		Format: int(format), Name: raw.Name, Version: raw.Version, Summary: raw.Summary,
		Authors: raw.Authors, License: raw.License, Minecraft: raw.Minecraft, AcceptMinecraft: raw.Accept,
		Loader:             model.Loader{Name: raw.Loader.Name, Version: raw.Loader.Version},
		ServerModsOnClient: raw.ServerModsOnClient,
		Targets:            targets, Prefer: prefer, Java: java, Mods: nil, ResourcePacks: nil, Shaders: nil,
	}
	seen := map[string]string{}
	for _, t := range []struct {
		name string
		in   map[string]rawEntry
		out  *map[string]Entry
	}{{"mods", raw.Mods, &m.Mods}, {"resourcepacks", raw.ResourcePacks, &m.ResourcePacks}, {"shaders", raw.Shaders, &m.Shaders}} {
		for _, key := range slices.Sorted(maps.Keys(t.in)) {
			path := []string{t.name, key}
			if !model.ValidKey(key) {
				return nil, c.fail(path, "a key is up to 64 of a-z, 0-9, - and _, starting with a letter or digit")
			}
			if other, ok := seen[key]; ok {
				return nil, c.fail(path, "the key is also used in ["+other+"]")
			}
			seen[key] = t.name
			e, err := c.entry(t.name, key, t.in[key])
			if err != nil {
				return nil, err
			}
			if *t.out == nil {
				*t.out = map[string]Entry{}
			}
			(*t.out)[key] = e
		}
	}
	return m, nil
}

// accept checks accept_minecraft.
func (c checker) accept(format int64, raw rawManifest) error {
	path := []string{"accept_minecraft"}
	switch {
	case !c.has(path...):
		return nil
	case format < FormatAccept:
		return c.fail(path, "needs format = 2")
	case len(raw.Accept) == 0:
		return c.fail(path, "must name at least one version")
	}
	for i, v := range raw.Accept {
		switch {
		case !model.IsMinecraftVersion(v):
			return c.fail(path, fmt.Sprintf("%q is not a release version such as 1.21", v))
		case v == raw.Minecraft:
			return c.fail(path, v+" is the pack's own version")
		case slices.Contains(raw.Accept[:i], v):
			return c.fail(path, v+" is listed twice")
		}
	}
	return nil
}

// java checks the [java] table.
func (c checker) java(format int64, raw model.JavaTables) (model.Java, error) {
	var out model.Java
	if !c.has("java") {
		return out, nil
	}
	if format < FormatJava {
		return out, c.fail([]string{"java"}, "needs format = 3")
	}
	for _, t := range []struct {
		side  model.Side
		table *model.JavaTable
	}{{model.SideClient, raw.Client}, {model.SideServer, raw.Server}} {
		if t.table == nil {
			continue
		}
		settings, field, err := t.table.Settings()
		if err != nil {
			e := c.fail([]string{"java", string(t.side), field}, err.Error())
			var why *model.Error
			if errors.As(err, &why) {
				e.Hint = why.Hint
			}
			return out, e
		}
		out = out.Set(t.side, settings)
	}
	return out, nil
}

// Equal reports whether two requests resolve the same way.
func (r Request) Equal(o Request) bool {
	a, b := r.normal(), o.normal()
	return a.Source == b.Source && a.Modrinth == b.Modrinth && a.CurseForge == b.CurseForge &&
		a.Repo == b.Repo && a.Tag == b.Tag && a.Asset == b.Asset && a.URL == b.URL &&
		a.SHA512 == b.SHA512 && a.Path == b.Path && a.Pin == b.Pin && a.Channel == b.Channel &&
		slices.Equal(a.IgnoreDependencies, b.IgnoreDependencies)
}

// normal spells out the default channel and ignores the order of the list.
func (r Request) normal() Request {
	if r.Channel == "" {
		r.Channel = model.ChannelRelease
	}
	r.IgnoreDependencies = slices.Sorted(slices.Values(r.IgnoreDependencies))
	return r
}
