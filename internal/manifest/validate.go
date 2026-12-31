package manifest

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rigerc/packdex/internal/model"
)

// The manifest formats. Format 2 adds accept_minecraft and format 3 [java]. Each
// is only needed for what it adds, so new packs start with format 1.
const (
	Format       = 1
	FormatAccept = 2
	FormatJava   = 3
)

// CheckField validates one string-valued resolution field, by its TOML name.
// The lock uses it for the copy it stores. Errors never quote URLs.
func CheckField(field, value string) error {
	var ok bool
	var want string
	switch field {
	case "source":
		ok, want = slices.Contains([]model.Source{model.Modrinth, model.CurseForge, model.GitHub, model.URL, model.Local}, model.Source(value)), "modrinth, curseforge, github, url or local"
	case "modrinth":
		n := utf8.RuneCountInString(value)
		ok, want = n >= 3 && n <= 64 && !strings.ContainsFunc(value, spaceOrSlash), "a Modrinth ID or slug of 3 to 64 characters"
	case "curseforge", "tag", "asset", "pin":
		ok, want = value != "", "a non-empty value"
	case "repo":
		ok, want = validRepo(value), "owner/name"
	case "url":
		return checkURL(value)
	case "sha512":
		ok, want = len(value) == 128 && isLowerHex(value), "128 lowercase hex characters"
	case "path":
		if !strings.HasPrefix(value, "jars/") {
			return fmt.Errorf("path must be a file below jars/, not %q", value)
		}
		return model.CheckRelPath(value)
	case "channel":
		ok, want = value == string(model.ChannelRelease) || value == string(model.ChannelBeta) || value == string(model.ChannelAlpha), "release, beta or alpha"
	default:
		return fmt.Errorf("unknown field %q", field)
	}
	if !ok {
		return fmt.Errorf("%s must be %s", field, want)
	}
	return nil
}

func spaceOrSlash(r rune) bool { return r == '/' || unicode.IsSpace(r) }

func isLowerHex(s string) bool {
	return strings.Trim(s, "0123456789abcdef") == ""
}

func validRepo(s string) bool {
	owner, name, found := strings.Cut(s, "/")
	const alnum = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-"
	return found && owner != "" && name != "" &&
		strings.Trim(owner, alnum) == "" && strings.Trim(name, alnum+"._") == ""
}

func checkURL(value string) error {
	rest, ok := strings.CutPrefix(value, "https://")
	if !ok || rest == "" || strings.ContainsFunc(value, unicode.IsSpace) {
		return errors.New("url must be an https:// address without spaces")
	}
	u, err := url.Parse(value)
	if err != nil {
		return errors.New("url is not a valid address")
	}
	if u.User != nil {
		return errors.New("url must not contain a user name or password")
	}
	return nil
}

var (
	javaFields  = []string{"memory", "min_memory", "flags"}
	entryFields = []string{
		"source", "modrinth", "curseforge", "repo", "tag", "asset", "url", "sha512", "path",
		"pin", "channel", "ignore_dependencies", "side", "optional", "default", "redistribute",
	}
	topFields = []string{
		"format", "name", "version", "summary", "authors", "license", "minecraft", "accept_minecraft",
		"server_mods_on_client", "targets", "loader", "sources", "java", "mods", "resourcepacks", "shaders",
	}
)

// knownPath reports whether a key path exists in the format. Names are matched
// exactly: the TOML decoder alone would accept "Pin" for "pin".
func knownPath(path []string) bool {
	if !slices.Contains(topFields, path[0]) {
		return false
	}
	switch path[0] {
	case "loader":
		return len(path) == 1 || len(path) == 2 && (path[1] == "name" || path[1] == "version")
	case "sources":
		return len(path) == 1 || len(path) == 2 && path[1] == "prefer"
	case "java":
		return len(path) == 1 || (path[1] == "client" || path[1] == "server") &&
			(len(path) == 2 || len(path) == 3 && slices.Contains(javaFields, path[2]))
	case "mods", "resourcepacks", "shaders":
		return len(path) <= 2 || len(path) == 3 && slices.Contains(entryFields, path[2])
	default:
		return len(path) == 1
	}
}

// checker turns validation failures into located errors.
type checker struct {
	lines map[string]int // dotted key path to line
}

func (c checker) has(path ...string) bool {
	_, ok := c.lines[strings.Join(path, "\x00")]
	return ok
}

func (c checker) fail(path []string, message string) *model.Error {
	where := Filename
	for n := len(path); n > 0; n-- {
		if line, ok := c.lines[strings.Join(path[:n], "\x00")]; ok {
			where += " line " + strconv.Itoa(line)
			break
		}
	}
	if len(path) > 0 {
		where += ": " + strings.Join(path, ".")
	}
	var entries []string
	if len(path) > 1 && (path[0] == "mods" || path[0] == "resourcepacks" || path[0] == "shaders") {
		entries = []string{path[1]}
	}
	return invalid(where+": "+message, entries)
}

func invalid(message string, entries []string) *model.Error {
	return &model.Error{
		Code: model.CodeManifestInvalid, Message: message,
		Hint: "Fix " + Filename + " and run the command again", Entries: entries, Err: nil,
	}
}

func (c checker) platforms(list []model.Source, path ...string) ([]model.Source, error) {
	if !c.has(path...) {
		return []model.Source{model.Modrinth, model.CurseForge}, nil
	}
	if len(list) == 0 {
		return nil, c.fail(path, "must list at least one platform")
	}
	for i, p := range list {
		if p != model.Modrinth && p != model.CurseForge {
			return nil, c.fail(path, fmt.Sprintf("%q is not modrinth or curseforge", p))
		}
		if slices.Contains(list[:i], p) {
			return nil, c.fail(path, fmt.Sprintf("%q is listed twice", p))
		}
	}
	return list, nil
}

func (c checker) entry(table, key string, raw rawEntry) (Entry, error) {
	at := func(field string) []string { return []string{table, key, field} }
	has := func(field string) bool { return c.has(table, key, field) }
	fail := func(field, message string) (Entry, error) {
		return Entry{}, c.fail(at(field), message)
	}

	curseforge, isText := raw.CurseForge.(string)
	if raw.CurseForge != nil && !isText {
		n, isNumber := raw.CurseForge.(int64)
		if !isNumber {
			return fail("curseforge", "must be a project ID or slug")
		}
		if n < 1 {
			return fail("curseforge", "a project ID is at least 1")
		}
		curseforge = strconv.FormatInt(n, 10)
	}

	for _, f := range []struct{ name, value string }{
		{"source", raw.Source}, {"modrinth", raw.Modrinth}, {"curseforge", curseforge},
		{"repo", raw.Repo}, {"tag", raw.Tag}, {"asset", raw.Asset}, {"url", raw.URL},
		{"sha512", raw.SHA512}, {"path", raw.Path}, {"pin", raw.Pin}, {"channel", raw.Channel},
	} {
		if !has(f.name) {
			continue
		}
		if err := CheckField(f.name, f.value); err != nil {
			e := c.fail(at(f.name), err.Error())
			if model.CodeOf(err) == model.CodeUnsafePath {
				e.Code = model.CodeUnsafePath
			}
			return Entry{}, e
		}
	}
	for i, d := range raw.IgnoreDependencies {
		if !model.ValidKey(d) || slices.Contains(raw.IgnoreDependencies[:i], d) {
			return fail("ignore_dependencies", fmt.Sprintf("%q is not a key or is listed twice", d))
		}
	}
	side := model.Side(raw.Side)
	if has("side") && side != model.SideBoth && side != model.SideClient && side != model.SideServer {
		return fail("side", "must be both, client or server")
	}

	source := model.Source(raw.Source)
	for _, need := range []struct {
		source model.Source
		fields []string
	}{{model.GitHub, []string{"repo"}}, {model.URL, []string{"url", "sha512"}}, {model.Local, []string{"path"}}} {
		for _, f := range need.fields {
			if source == need.source && !has(f) {
				return Entry{}, c.fail([]string{table, key}, fmt.Sprintf("source %q needs %s", source, f))
			}
		}
	}
	for _, only := range []struct {
		field  string
		source model.Source
	}{{"repo", model.GitHub}, {"tag", model.GitHub}, {"asset", model.GitHub}, {"url", model.URL}, {"path", model.Local}} {
		if has(only.field) && source != only.source {
			return fail(only.field, fmt.Sprintf("needs source = %q", only.source))
		}
	}
	if has("pin") {
		// Only platform releases are chosen by pin; elsewhere it would be ignored.
		switch source {
		case model.GitHub:
			return fail("pin", "does not work with source \"github\"; use tag to choose a release")
		case model.URL, model.Local:
			return fail("pin", fmt.Sprintf("does not work with source %q, which names one exact file; remove it", source))
		}
	}
	if has("default") && !raw.Optional {
		return fail("default", "needs optional = true")
	}

	return Entry{
		Request: Request{
			Source: source, Modrinth: raw.Modrinth, CurseForge: curseforge,
			Repo: raw.Repo, Tag: raw.Tag, Asset: raw.Asset, URL: raw.URL, SHA512: raw.SHA512,
			Path: raw.Path, Pin: raw.Pin, Channel: model.Channel(raw.Channel),
			IgnoreDependencies: raw.IgnoreDependencies,
		},
		Side: side, Optional: raw.Optional, Default: raw.Default, Redistribute: raw.Redistribute,
	}, nil
}
