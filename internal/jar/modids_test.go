package jar

import (
	"archive/zip"
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func zipOf(t *testing.T, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func mods(ids ...string) string {
	var b strings.Builder
	b.WriteString("modLoader=\"javafml\"\n")
	for _, id := range ids {
		b.WriteString("[[mods]]\nmodId=\"" + id + "\"\nversion=\"${file.jarVersion}\"\n")
	}
	b.WriteString("[[dependencies.x]]\nmodId=\"neoforge\"\n")
	return b.String()
}

func writeJar(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mod.jar")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// ids reads a jar and lists its mod IDs.
func ids(path string, lim limits) (own, nested []string, err error) {
	m, err := read(path, model.LoaderNeoForge, lim)
	return slices.Sorted(maps.Keys(m.Mods)), slices.Sorted(maps.Keys(m.Nested)), err
}

func TestModIDs(t *testing.T) {
	deep := zipOf(t, map[string]string{neoForgeToml: mods("deep")})
	lib := zipOf(t, map[string]string{forgeToml: mods("lib", "main"), "META-INF/jarjar/deep.jar": deep})
	plainLib := zipOf(t, map[string]string{"a.class": "x"})

	tests := []struct {
		name        string
		files       map[string]string
		own, nested []string
		fails       bool
	}{
		{name: "neoforge wins over forge", files: map[string]string{neoForgeToml: mods("b", "a"), forgeToml: mods("old")}, own: []string{"a", "b"}},
		{name: "forge fallback", files: map[string]string{forgeToml: mods("old")}, own: []string{"old"}},
		{name: "resource pack", files: map[string]string{"pack.mcmeta": "{}"}},
		{
			name: "nested",
			files: map[string]string{
				neoForgeToml:               mods("main"),
				jarJarMeta:                 `{"jars":[{"path":"META-INF/jarjar/lib.jar"},{"path":"libs/plain.jar"}]}`,
				"META-INF/jarjar/lib.jar":  lib,
				"libs/plain.jar":           plainLib,
				"META-INF/other/skip.jar":  "not scanned",
				"META-INF/jarjar/note.txt": "x",
			},
			own: []string{"main"}, nested: []string{"deep", "lib"},
		},
		{name: "placeholder id skipped", files: map[string]string{neoForgeToml: mods("${mod_id}", "real")}, own: []string{"real"}},
		{name: "unquoted placeholder", files: map[string]string{neoForgeToml: "[[mods]]\nmodId=\"a\"\nversion=${version}\n"}, own: []string{"a"}},
		{name: "invalid toml with readable mods", files: map[string]string{neoForgeToml: "[[mods]]\nmodId='a' # x\nbad line\n[[dependencies.a]]\nmodId=\"dep\"\n"}, own: []string{"a"}},
		{name: "byte order mark", files: map[string]string{neoForgeToml: "\xef\xbb\xbf" + mods("a")}, own: []string{"a"}},
		{name: "broken toml", files: map[string]string{neoForgeToml: "not [ toml"}, fails: true},
		{name: "broken jarjar metadata", files: map[string]string{neoForgeToml: mods("a"), jarJarMeta: "{", "META-INF/jarjar/d.jar": deep}, own: []string{"a"}, fails: true},
		{name: "listed jar missing", files: map[string]string{jarJarMeta: `{"jars":[{"path":"META-INF/jarjar/no.jar"}]}`}, fails: true},
		{name: "corrupt nested jar", files: map[string]string{neoForgeToml: mods("a"), "META-INF/jarjar/x.jar": "junk"}, own: []string{"a"}, fails: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			own, nested, err := ids(writeJar(t, zipOf(t, tt.files)), defaultLimits())
			if (err != nil) != tt.fails {
				t.Fatalf("err = %v", err)
			}
			if err != nil && model.CodeOf(err) != model.CodeIntegrity {
				t.Fatalf("code = %s", model.CodeOf(err))
			}
			if !slices.Equal(own, tt.own) || !slices.Equal(nested, tt.nested) {
				t.Fatalf("own = %v, nested = %v", own, nested)
			}
		})
	}
}

func TestModIDsLimits(t *testing.T) {
	inner := zipOf(t, map[string]string{neoForgeToml: mods("inner")})
	middle := zipOf(t, map[string]string{"META-INF/jarjar/i.jar": inner})
	outer := writeJar(t, zipOf(t, map[string]string{neoForgeToml: mods("a"), "META-INF/jarjar/m.jar": middle, "META-INF/jarjar/n.jar": inner}))

	base := defaultLimits()
	tests := map[string]func(*limits){
		"depth":    func(l *limits) { l.depth = 1 },
		"count":    func(l *limits) { l.jars = 1 },
		"jar size": func(l *limits) { l.jarSize = 10 },
		"total":    func(l *limits) { l.total = int64(len(middle)) },
		"metadata": func(l *limits) { l.metadata = 10 },
	}
	for name, shrink := range tests {
		t.Run(name, func(t *testing.T) {
			lim := base
			shrink(&lim)
			if _, _, err := ids(outer, lim); err == nil {
				t.Fatal("limit not enforced")
			}
		})
	}
}

func TestModIDsUnreadable(t *testing.T) {
	if _, _, err := ids(writeJar(t, "junk"), defaultLimits()); model.CodeOf(err) != model.CodeIntegrity {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := ids(filepath.Join(t.TempDir(), "none"), defaultLimits()); err == nil {
		t.Fatal("missing file accepted")
	}
}

func modOf(id, version string) string {
	return "[[mods]]\nmodId=\"" + id + "\"\nversion=\"" + version + "\"\n"
}

func TestReadVersions(t *testing.T) {
	const manifest = "Manifest-Version: 1.0\r\nImplementation-Version: 1.21.1-6.0.7\r\nX: y\r\n"
	old := zipOf(t, map[string]string{neoForgeToml: modOf("lib", "1.0.4") + modOf("main", "9")})
	newer := zipOf(t, map[string]string{neoForgeToml: modOf("lib", "1.0.10") + modOf("vague", "${file.jarVersion}")})
	named := zipOf(t, map[string]string{neoForgeToml: modOf("named", "${file.jarVersion}"), "META-INF/MANIFEST.MF": manifest})
	tests := []struct {
		name         string
		files        map[string]string
		mods, nested map[string]string
	}{
		{"plain", map[string]string{neoForgeToml: modOf("a", " 1.0 ")}, map[string]string{"a": "1.0"}, map[string]string{}},
		{"from the manifest", map[string]string{neoForgeToml: modOf("a", "${file.jarVersion}"), "META-INF/MANIFEST.MF": manifest}, map[string]string{"a": "1.21.1-6.0.7"}, map[string]string{}},
		{"no manifest", map[string]string{neoForgeToml: modOf("a", "${file.jarVersion}")}, map[string]string{"a": ""}, map[string]string{}},
		{"other placeholder", map[string]string{neoForgeToml: modOf("a", "${version}")}, map[string]string{"a": ""}, map[string]string{}},
		{"absurd", map[string]string{neoForgeToml: modOf("a", strings.Repeat("1", 300)) + modOf("b", `1\u0007`)}, map[string]string{"a": "", "b": ""}, map[string]string{}},
		{"sloppy file", map[string]string{neoForgeToml: modOf("a", "1") + "bad line\n"}, map[string]string{"a": "1"}, map[string]string{}},
		{
			"newest nested copy, each with its own manifest", map[string]string{
				neoForgeToml: modOf("main", "10"), "META-INF/jarjar/a.jar": newer, "META-INF/jarjar/b.jar": old,
				"META-INF/jars/c.jar": named, jarJarMeta: `{"jars":[{"path":"META-INF/jars/c.jar"}]}`,
			},
			map[string]string{"main": "10"}, map[string]string{"lib": "1.0.10", "vague": "", "named": "1.21.1-6.0.7"},
		},
		{"newer copy of an own mod", map[string]string{neoForgeToml: modOf("lib", "1.0.9"), "META-INF/jarjar/a.jar": newer}, map[string]string{"lib": "1.0.9"}, map[string]string{"lib": "1.0.10", "vague": ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Read(writeJar(t, zipOf(t, tt.files)), model.LoaderNeoForge)
			if err != nil || !maps.Equal(got.Mods, tt.mods) || !maps.Equal(got.Nested, tt.nested) || got.Nested == nil {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
	for text, want := range map[string]map[string]string{
		`{"id":"sable-x","version":"2","provides":["old"]}`: {"sable_x": "2", "old": "2"}, `{`: {}, `{}`: {},
	} {
		got, err := Read(writeJar(t, zipOf(t, map[string]string{"fabric.mod.json": text})), model.LoaderNeoForge)
		if err != nil || len(got.Mods) != 0 || got.Nested == nil || !maps.Equal(got.Nested, want) {
			t.Errorf("fabric %s: %+v, %v", text, got, err)
		}
	}
}
