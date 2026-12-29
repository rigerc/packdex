package jar

import (
	"archive/zip"
	"bytes"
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
		{name: "broken jarjar metadata", files: map[string]string{neoForgeToml: mods("a"), jarJarMeta: "{", "META-INF/jarjar/d.jar": deep}, own: []string{"a"}, nested: []string{"deep"}, fails: true},
		{name: "listed jar missing", files: map[string]string{jarJarMeta: `{"jars":[{"path":"META-INF/jarjar/no.jar"}]}`}, fails: true},
		{name: "corrupt nested jar", files: map[string]string{neoForgeToml: mods("a"), "META-INF/jarjar/x.jar": "junk"}, own: []string{"a"}, fails: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			own, nested, err := ModIDs(writeJar(t, zipOf(t, tt.files)))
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
			if _, _, err := modIDs(outer, lim); err == nil {
				t.Fatal("limit not enforced")
			}
		})
	}
}

func TestModIDsUnreadable(t *testing.T) {
	if _, _, err := ModIDs(writeJar(t, "junk")); model.CodeOf(err) != model.CodeIntegrity {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := ModIDs(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Fatal("missing file accepted")
	}
}
