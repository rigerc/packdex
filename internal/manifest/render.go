package manifest

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// Render writes a new manifest from scratch, for init and import.
func Render(m *Manifest) ([]byte, error) {
	var b strings.Builder
	line := func(key, value string) { b.WriteString(key + " = " + value + "\n") }
	optional := func(key, value string) {
		if value != "" {
			line(key, quote(value))
		}
	}
	format := m.Format
	if format == 0 {
		format = Format
		if len(m.AcceptMinecraft) > 0 {
			format = FormatAccept
		}
		if !m.Java.Client.IsZero() || !m.Java.Server.IsZero() {
			format = FormatJava
		}
	}
	line("format", strconv.Itoa(format))
	line("name", quote(m.Name))
	line("version", quote(m.Version))
	optional("summary", m.Summary)
	if len(m.Authors) > 0 {
		line("authors", quoteList(m.Authors))
	}
	optional("license", m.License)
	line("minecraft", quote(m.Minecraft))
	if len(m.AcceptMinecraft) > 0 {
		line("accept_minecraft", quoteList(m.AcceptMinecraft))
	}
	both := []model.Source{model.Modrinth, model.CurseForge}
	if len(m.Targets) > 0 && !slices.Equal(m.Targets, both) {
		line("targets", quoteList(m.Targets))
	}
	if m.ServerModsOnClient {
		line("server_mods_on_client", "true")
	}
	b.WriteString("\n[loader]\n")
	line("name", quote(m.Loader.Name))
	line("version", quote(m.Loader.Version))
	if len(m.Prefer) > 0 && !slices.Equal(m.Prefer, both) {
		b.WriteString("\n[sources]\n")
		line("prefer", quoteList(m.Prefer))
	}
	for _, side := range []model.Side{model.SideClient, model.SideServer} {
		settings := m.Java.Get(side)
		if settings.IsZero() {
			continue
		}
		b.WriteString("\n[java." + string(side) + "]\n")
		for _, f := range javaValues(settings) {
			line(f.name, f.value)
		}
	}
	for _, t := range model.Types() {
		entries := m.Table(t)
		if len(entries) == 0 && t != model.TypeMod {
			continue
		}
		b.WriteString("\n[" + t.Table() + "]\n")
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			if !model.ValidKey(key) {
				return nil, invalid(fmt.Sprintf("%q is not a valid key", key), []string{key})
			}
			line(key, inlineEntry(entries[key]))
		}
	}
	out := []byte(b.String())
	if _, err := Parse(out); err != nil {
		return nil, err
	}
	return out, nil
}

type field struct{ name, value string }

// entryValues lists an entry's set fields with their TOML values, in the order
// they are written.
func entryValues(e Entry) []field {
	var out []field
	add := func(name, value string) { out = append(out, field{name: name, value: value}) }
	str := func(name, value string) {
		if value != "" {
			add(name, quote(value))
		}
	}
	str("source", string(e.Source))
	str("modrinth", e.Modrinth)
	if n, err := strconv.ParseInt(e.CurseForge, 10, 64); err == nil && n > 0 && strconv.FormatInt(n, 10) == e.CurseForge {
		add("curseforge", e.CurseForge)
	} else {
		str("curseforge", e.CurseForge)
	}
	str("repo", e.Repo)
	str("tag", e.Tag)
	str("asset", e.Asset)
	str("url", e.URL)
	str("sha512", e.SHA512)
	str("path", e.Path)
	str("pin", e.Pin)
	str("channel", string(e.Channel))
	if len(e.IgnoreDependencies) > 0 {
		add("ignore_dependencies", quoteList(e.IgnoreDependencies))
	}
	str("side", string(e.Side))
	if e.Optional {
		add("optional", "true")
	}
	if e.Default != nil {
		add("default", strconv.FormatBool(*e.Default))
	}
	if e.Redistribute != nil {
		add("redistribute", strconv.FormatBool(*e.Redistribute))
	}
	return out
}

// javaValues is entryValues for a [java] side.
func javaValues(s model.JavaSettings) []field {
	var out []field
	t := s.Table()
	if t.Memory != nil {
		out = append(out, field{name: "memory", value: quote(*t.Memory)})
	}
	if t.MinMemory != nil {
		out = append(out, field{name: "min_memory", value: quote(*t.MinMemory)})
	}
	if t.Flags != nil {
		out = append(out, field{name: "flags", value: quoteList(*t.Flags)})
	}
	return out
}

func inlineEntry(e Entry) string { return inlineTable(entryValues(e)) }

func inlineTable(values []field) string {
	var parts []string
	for _, f := range values {
		parts = append(parts, f.name+" = "+f.value)
	}
	if len(parts) == 0 {
		return "{}"
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

func quoteList[S ~string](values []S) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = quote(string(v))
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// quote writes a TOML basic string.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
