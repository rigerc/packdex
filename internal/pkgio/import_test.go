package pkgio

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

type fixtures struct {
	modrinth   *fakePlatform
	curseForge *fakePlatform
	fetcher    *fakeFetcher
}

func newFixtures(t testing.TB) fixtures {
	return fixtures{modrinth: newPlatform(model.Modrinth), curseForge: newPlatform(model.CurseForge), fetcher: newFetcher(t)}
}

func (f fixtures) options(t testing.TB) ImportOptions {
	return ImportOptions{Modrinth: f.modrinth, CurseForge: f.curseForge, Fetcher: f.fetcher, TempDir: t.TempDir(), Limits: Limits{Files: 0, TotalSize: 0, Ratio: 0}}
}

func imported(t *testing.T, source string, o ImportOptions) *Imported {
	t.Helper()
	im, err := Import(context.Background(), source, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = im.Close() })
	return im
}

// written writes the pack and checks it reads back as a fresh, valid pack.
func written(t *testing.T, im *Imported) (string, *manifest.Manifest, *lock.Lock) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "pack")
	if err := im.Write(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, manifest.Filename)) //nolint:gosec // written by the test
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(dir, lock.Filename)) //nolint:gosec // written by the test
	if err != nil {
		t.Fatal(err)
	}
	l, err := lock.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Validate(l, m); err != nil {
		t.Fatal(err)
	}
	if s := lock.Compare(l, m); s.Stale() {
		t.Fatalf("imported lock is stale: %+v", s)
	}
	return dir, m, l
}

func indexEntry(t testing.TB, path, name, env string, downloads ...string) string {
	t.Helper()
	data := content(name)
	h := hashesOf(t, data)
	return fmt.Sprintf(`{"path":%q,"hashes":{"sha1":%q,"sha512":%q},"downloads":["%s"],"fileSize":%d%s}`,
		path, h.SHA1, h.SHA512, strings.Join(downloads, `","`), len(data), env)
}

func mrIndexJSON(deps string, files ...string) string {
	return `{"formatVersion":1,"game":"minecraft","name":"Imp","versionId":"2.0","summary":"s","dependencies":{` + deps +
		`},"files":[` + strings.Join(files, ",") + `]}`
}

const neoDeps = `"minecraft":"1.21.1","neoforge":"21.1.200"`

func TestImportMrpack(t *testing.T) {
	f := newFixtures(t)
	lib := f.modrinth.add(t, "LIBLIBLI", "VERSVERS", "lib", "lib.jar", model.TypeMod, model.SideBoth)
	app := f.modrinth.add(t, "APPAPPAP", "VERSAPPS", "app-mod", "app.jar", model.TypeMod, model.SideBoth)
	f.modrinth.add(t, "OVEROVER", "VERSOVER", "over", "over.jar", model.TypeMod, model.SideBoth)
	f.modrinth.releases[1].Dependencies = []platform.Dependency{dependencyOn(lib.File.ProjectID)}

	optional := `,"env":{"client":"optional","server":"unsupported"}`
	source := makeZip(t,
		file("modrinth.index.json", mrIndexJSON(neoDeps,
			indexEntry(t, "mods/lib.jar", "lib.jar", "", lib.File.URL),
			indexEntry(t, "mods/app.jar", "app.jar", optional, app.File.URL),
			indexEntry(t, "mods/gh.jar", "gh.jar", "", "https://github.com/o/r/releases/download/v1%2B2/gh[1].jar"),
			indexEntry(t, "mods/web.jar", "web.jar", `,"env":{"client":"unsupported","server":"required"}`, "https://gitlab.com/x/web.jar"),
			indexEntry(t, "datapacks/d.zip", "d.zip", "", "https://gitlab.com/x/d.zip"),
		)),
		file("overrides/mods/over.jar", string(content("over.jar"))),
		file("overrides/mods/own.jar", string(content("own.jar"))),
		file("overrides/config/a.txt", "a"),
		file("overrides/.DS_Store", "junk"),
		file("client-overrides/mods/mine.jar", string(content("mine.jar"))),
		file("client-overrides/resourcepacks/rp.zip", "unknown pack"),
		file("server-overrides/server.properties", "p"),
	)
	im := imported(t, source, f.options(t))
	dir, m, l := written(t, im)

	if m.Name != "Imp" || m.Version != "2.0" || m.Loader.Version != "21.1.200" {
		t.Errorf("manifest %+v", m)
	}
	wantSources := map[string]model.Source{
		"lib": model.Modrinth, "app-mod": model.Modrinth, "over": model.Modrinth, "gh": model.GitHub,
		"web": model.URL, "own": model.Local, "mine": model.Local,
	}
	if len(l.Entries) != len(wantSources) {
		t.Fatalf("entries %v", sortedKeys(l.Entries))
	}
	for key, source := range wantSources {
		if l.Entries[key].Source != source {
			t.Errorf("%s: source %s", key, l.Entries[key].Source)
		}
	}
	if got := l.Entries["app-mod"].Dependencies; !slices.Equal(got, []string{"lib"}) {
		t.Errorf("dependencies %v", got)
	}
	if e := m.Mods["app-mod"]; !e.Optional || e.Side != model.SideClient || e.Modrinth != "" || e.Pin != "" {
		t.Errorf("app-mod %+v", e)
	}
	if e := m.Mods["gh"]; e.Repo != "o/r" || e.Tag != "v1+2" || e.Asset != `gh\[1].jar` {
		t.Errorf("gh %+v", e)
	}
	if m.Mods["web"].Side != model.SideServer || m.Mods["mine"].Side != model.SideClient || m.Mods["own"].Path != "jars/own.jar" {
		t.Errorf("web %+v mine %+v own %+v", m.Mods["web"], m.Mods["mine"], m.Mods["own"])
	}
	var paths []string
	for _, file := range im.Files {
		paths = append(paths, file.Path)
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(file.Path))); err != nil {
			t.Error(err)
		}
	}
	want := []string{
		"files/client/resourcepacks/rp.zip", "files/common/config/a.txt", "files/common/datapacks/d.zip",
		"files/server/server.properties", "jars/mine.jar", "jars/own.jar",
	}
	if !slices.Equal(paths, want) {
		t.Errorf("files %v", paths)
	}
}

// An exported pack imports back to the same files.
func TestImportOwnExport(t *testing.T) {
	o := tablePack(t)
	report, _, _ := export(t, o)
	f := newFixtures(t)
	for _, name := range []string{"mr.jar", "paired.jar"} {
		f.modrinth.add(t, strings.ToUpper(name[:2])+"AAAAAA", "VERSVERS", name[:2], name, model.TypeMod, model.SideBoth)
	}
	im := imported(t, report.Output, f.options(t))
	_, _, l := written(t, im)
	var files []string
	for _, e := range l.Entries {
		files = append(files, e.File().Filename)
	}
	slices.Sort(files)
	if !slices.Equal(files, []string{"cf.jar", "gh mod.jar", "local.jar", "mr.jar", "paired.jar", "url.jar"}) {
		t.Errorf("files %v", files)
	}
}

func cfManifestJSON(loader, mc, overrides string, files ...string) string {
	return `{"minecraft":{"version":"` + mc + `","modLoaders":[{"id":"` + loader + `","primary":true}]},` +
		`"manifestType":"minecraftModpack","manifestVersion":1,"name":"CF","version":"3","author":"me",` +
		`"overrides":"` + overrides + `","files":[` + strings.Join(files, ",") + `]}`
}

func TestImportCurseForge(t *testing.T) {
	f := newFixtures(t)
	f.curseForge.add(t, "20", "200", "second", "second.jar", model.TypeMod, model.SideBoth)
	f.curseForge.add(t, "10", "100", "shared", "first.jar", model.TypeMod, "")
	f.curseForge.add(t, "30", "300", "shared", "pack.zip", model.TypeShader, "")
	f.modrinth.add(t, "OVEROVER", "VERSOVER", "over", "over.jar", model.TypeMod, model.SideClient)
	source := makeZip(t,
		file("manifest.json", cfManifestJSON("neoforge-1.20.1-47.1.106", "1.20.1", "stuff",
			`{"projectID":30,"fileID":300,"required":true}`,
			`{"projectID":20,"fileID":200,"required":false}`,
			`{"projectID":10,"fileID":100,"required":true}`)),
		file("stuff/mods/over.jar", string(content("over.jar"))),
		file("stuff/config/x.cfg", "x"),
		file("modlist.html", "<ul/>"),
	)
	im := imported(t, source, f.options(t))
	_, m, l := written(t, im)
	if m.Loader.Version != "47.1.106" || !slices.Equal(m.Authors, []string{"me"}) {
		t.Errorf("manifest %+v", m)
	}
	if !slices.Equal(sortedKeys(l.Entries), []string{"over", "second", "shared", "shared-2"}) {
		t.Fatalf("keys %v", sortedKeys(l.Entries))
	}
	second := m.Mods["second"]
	if !second.Optional || second.Default == nil || *second.Default || second.Source != model.CurseForge || second.CurseForge != "" {
		t.Errorf("second %+v", second)
	}
	if m.Shaders["shared-2"].CurseForge != "30" || l.Entries["shared-2"].File().Hashes.SHA512 == "" || l.Entries["shared"].Pairing != model.PairPending {
		t.Errorf("shared-2 %+v", m.Shaders["shared-2"])
	}
	if len(im.Files) != 1 || im.Files[0].Path != "files/common/config/x.cfg" {
		t.Errorf("files %v", im.Files)
	}
}

func TestImportCurseForgeFailures(t *testing.T) {
	source := makeZip(t, file("manifest.json", cfManifestJSON("neoforge-21.1.1", "1.21.1", "overrides", `{"projectID":1,"fileID":2,"required":true}`)))
	f := newFixtures(t)
	o := f.options(t)
	o.CurseForge = nil
	if _, err := Import(context.Background(), source, o); model.CodeOf(err) != model.CodeKeyMissing {
		t.Errorf("without a key: %v", err)
	}
	if _, err := Import(context.Background(), source, f.options(t)); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("unknown file: %v", err)
	}
}

func packwizFiles(t *testing.T) map[string]string {
	t.Helper()
	sum := func(format, data string) string {
		got, err := digest(format, strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	meta := map[string]string{
		"mods/sodium.pw.toml": fmt.Sprintf(`name = "Sodium"
filename = "sodium.jar"
side = "client"
pin = true
[download]
url = "https://cdn.modrinth.com/data/SODSODSO/versions/VERSSODI/sodium.jar"
hash-format = "sha512"
hash = %q
[update.modrinth]
mod-id = "SODSODSO"
version = "VERSSODI"
`, sum("sha512", string(content("sodium.jar")))),
		"mods/jei.pw.toml": fmt.Sprintf(`name = "JEI"
filename = "jei.jar"
side = "both"
[download]
hash-format = "murmur2"
hash = %q
mode = "metadata:curseforge"
[option]
optional = true
[update.curseforge]
file-id = 500
project-id = 50
`, sum("murmur2", string(content("jei.jar")))),
		"mods/web.pw.toml": fmt.Sprintf(`name = "Web"
filename = "web.jar"
side = "server"
[download]
url = "https://example.org/web.jar"
hash-format = "sha256"
hash = %q
[option]
optional = true
default = true
`, sum("sha256", string(content("web.jar")))),
		"config/a.toml": "a = 1\n",
	}
	index := "hash-format = \"sha256\"\n"
	for _, name := range sortedKeys(meta) {
		index += fmt.Sprintf("[[files]]\nfile = %q\nhash = %q\nmetafile = %v\n", name, sum("sha256", meta[name]), strings.HasSuffix(name, ".pw.toml"))
	}
	meta["index.toml"] = index
	meta["pack.toml"] = fmt.Sprintf(`name = "PW"
author = "me"
version = "1"
pack-format = "packwiz:1.1.0"
[index]
file = "index.toml"
hash-format = "sha256"
hash = %q
[versions]
minecraft = "1.21.1"
neoforge = "21.1.200"
`, sum("sha256", index))
	return meta
}

func packwizFixtures(t *testing.T) fixtures {
	f := newFixtures(t)
	f.modrinth.add(t, "SODSODSO", "VERSSODI", "sodium", "sodium.jar", model.TypeMod, model.SideClient)
	f.curseForge.add(t, "50", "500", "jei", "jei.jar", model.TypeMod, model.SideBoth)
	return f
}

func TestImportPackwiz(t *testing.T) {
	files := packwizFiles(t)
	dir := t.TempDir()
	writeFiles(t, dir, files)
	var zipped []zipFile
	for _, name := range sortedKeys(files) {
		zipped = append(zipped, file("wrapper/"+name, files[name]))
	}
	for name, source := range map[string]string{"folder": dir, "zip": makeZip(t, zipped...)} {
		t.Run(name, func(t *testing.T) {
			f := packwizFixtures(t)
			im := imported(t, source, f.options(t))
			_, m, l := written(t, im)
			if e := m.Mods["sodium"]; e.Pin != "VERSSODI" || e.Side != "" || l.Entries["sodium"].Side != model.SideClient {
				t.Errorf("sodium %+v", e)
			}
			if e := m.Mods["jei"]; !e.Optional || e.Default == nil || *e.Default || e.Pin != "" {
				t.Errorf("jei %+v", e)
			}
			if e := m.Mods["web"]; e.Source != model.URL || e.Side != model.SideServer || !e.Optional || e.Default != nil {
				t.Errorf("web %+v", e)
			}
			if len(im.Files) != 1 || im.Files[0].Path != "files/common/config/a.toml" {
				t.Errorf("files %v", im.Files)
			}
			if !slices.Equal(f.fetcher.asked, []string{"mods/jei.jar", "mods/web.jar"}) {
				t.Errorf("downloaded %v", f.fetcher.asked)
			}
		})
	}
}

func TestImportPackwizFailures(t *testing.T) {
	tests := []struct {
		name     string
		file     string
		old, new string
		code     model.Code
	}{
		{name: "index hash", file: "index.toml", old: "hash-format", new: "# x\nhash-format", code: model.CodeIntegrity},
		{name: "file hash", file: "config/a.toml", old: "1", new: "2", code: model.CodeIntegrity},
		{name: "loader", file: "pack.toml", old: "neoforge =", new: "forge =", code: model.CodeImportInvalid},
		{name: "old minecraft", file: "pack.toml", old: "1.21.1", new: "1.19.2", code: model.CodeImportInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := packwizFiles(t)
			files[tt.file] = strings.Replace(files[tt.file], tt.old, tt.new, 1)
			dir := t.TempDir()
			writeFiles(t, dir, files)
			if _, err := Import(context.Background(), dir, packwizFixtures(t).options(t)); model.CodeOf(err) != tt.code {
				t.Errorf("got %v", err)
			}
		})
	}
	t.Run("symlink", func(t *testing.T) {
		dir := t.TempDir()
		writeFiles(t, dir, packwizFiles(t))
		target := filepath.Join(dir, "config", "a.toml")
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/etc/hostname", target); err != nil {
			t.Skip(err)
		}
		if _, err := Import(context.Background(), dir, packwizFixtures(t).options(t)); model.CodeOf(err) != model.CodeUnsafePath {
			t.Errorf("got %v", err)
		}
	})
}

func TestImportRejects(t *testing.T) {
	ok := file("modrinth.index.json", mrIndexJSON(neoDeps))
	lib := indexEntry(t, "mods/a.jar", "a.jar", "", "https://gitlab.com/a.jar")
	tests := []struct {
		name   string
		files  []zipFile
		limits Limits
		code   model.Code
	}{
		{name: "traversal", files: []zipFile{ok, file("overrides/../../x", "x")}, code: model.CodeUnsafePath},
		{name: "absolute", files: []zipFile{ok, file("/etc/x", "x")}, code: model.CodeUnsafePath},
		{name: "backslash", files: []zipFile{ok, file(`overrides\x`, "x")}, code: model.CodeUnsafePath},
		{name: "reserved", files: []zipFile{ok, file("overrides/.packdex/state.json", "x")}, code: model.CodeUnsafePath},
		{name: "case duplicate", files: []zipFile{ok, file("overrides/A", "x"), file("overrides/a", "x")}, code: model.CodeUnsafePath},
		{name: "symlink", files: []zipFile{ok, {name: "overrides/l", data: "/etc", mode: os.ModeSymlink | 0o777}}, code: model.CodeUnsafePath},
		{name: "too many", files: []zipFile{ok, file("a", "x")}, limits: Limits{Files: 1, TotalSize: 0, Ratio: 0}, code: model.CodeImportInvalid},
		{name: "too big", files: []zipFile{ok, file("overrides/a", strings.Repeat("x", 500))}, limits: Limits{Files: 0, TotalSize: 400, Ratio: 0}, code: model.CodeImportInvalid},
		{name: "bomb", files: []zipFile{ok, file("overrides/a", strings.Repeat("\x00", 8<<20))}, code: model.CodeImportInvalid},
		{name: "forge", files: []zipFile{file("modrinth.index.json", mrIndexJSON(`"minecraft":"1.21.1","forge":"1"`))}, code: model.CodeImportInvalid},
		{name: "two loaders", files: []zipFile{file("modrinth.index.json", mrIndexJSON(`"minecraft":"1.21.1","fabric-loader":"0.20.1","neoforge":"21.1.200"`))}, code: model.CodeImportInvalid},
		{name: "bad loader version", files: []zipFile{file("modrinth.index.json", mrIndexJSON(`"minecraft":"1.21.1","fabric-loader":"latest"`))}, code: model.CodeImportInvalid},
		{name: "path outside", files: []zipFile{file("modrinth.index.json", mrIndexJSON(neoDeps, indexEntry(t, "../a.jar", "a.jar", "", "https://gitlab.com/a.jar")))}, code: model.CodeUnsafePath},
		{name: "plain http", files: []zipFile{file("modrinth.index.json", mrIndexJSON(neoDeps, indexEntry(t, "mods/a.jar", "a.jar", "", "http://example.org/a.jar")))}, code: model.CodeImportInvalid},
		{name: "override replaces", files: []zipFile{file("modrinth.index.json", mrIndexJSON(neoDeps, lib)), file("overrides/mods/a.jar", "other")}, code: model.CodeImportInvalid},
		{name: "not a pack", files: []zipFile{file("readme", "x")}, code: model.CodeImportInvalid},
		{name: "bad json", files: []zipFile{file("modrinth.index.json", "{")}, code: model.CodeImportInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := newFixtures(t).options(t)
			o.Limits = tt.limits
			_, err := Import(context.Background(), makeZip(t, tt.files...), o)
			if model.CodeOf(err) != tt.code {
				t.Errorf("got %v", err)
			}
			if left, _ := os.ReadDir(o.TempDir); len(left) != 0 {
				t.Error("staging was left behind")
			}
		})
	}
}

func TestWrite(t *testing.T) {
	source := makeZip(t, file("modrinth.index.json", mrIndexJSON(neoDeps)), file("overrides/config/a", "x"))
	im := imported(t, source, newFixtures(t).options(t))

	full := t.TempDir()
	writeFiles(t, full, map[string]string{"keep": "me"})
	if err := im.Write(full); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("non-empty target: %v", err)
	}

	empty := t.TempDir()
	if err := im.Write(empty); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(empty); len(left) != 3 {
		t.Errorf("got %d items, want files, packdex.lock and packdex.toml", len(left))
	}

	// A failure part way through leaves no trace.
	im.Files = append(im.Files, File{Path: "files/common/z", staged: filepath.Join(t.TempDir(), "missing")})
	missing := filepath.Join(t.TempDir(), "new")
	if err := im.Write(missing); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Error("a half-written pack was left")
	}
	existing := t.TempDir()
	if err := im.Write(existing); err == nil {
		t.Fatal("no error")
	}
	if left, _ := os.ReadDir(existing); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func FuzzImport(f *testing.F) {
	seed := func(files ...zipFile) {
		data, err := os.ReadFile(makeZip(f, files...))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	seed(file("modrinth.index.json", mrIndexJSON(neoDeps, indexEntry(f, "mods/a.jar", "a.jar", "", "https://gitlab.com/a.jar"))), file("overrides/mods/b.jar", "b"))
	seed(file("manifest.json", cfManifestJSON("neoforge-21.1.1", "1.21.1", "overrides")), file("overrides/a", "x"))
	seed(file("pack.toml", "[versions]\nminecraft = \"1.21.1\"\nneoforge = \"21.1.1\"\n"), file("index.toml", "[[files]]\nfile = \"a\"\n"), file("a", "a"))
	raw, err := json.Marshal("x")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(raw)
	f.Fuzz(func(t *testing.T, data []byte) {
		name := filepath.Join(t.TempDir(), "in.zip")
		if err := os.WriteFile(name, data, 0o600); err != nil {
			t.Fatal(err)
		}
		o := newFixtures(t).options(t)
		o.Limits = Limits{Files: 50, TotalSize: 1 << 20, Ratio: 0}
		im, err := Import(context.Background(), name, o)
		if err != nil {
			return
		}
		defer func() { _ = im.Close() }()
		for _, file := range im.Files {
			if err := model.CheckRelPath(file.Path); err != nil {
				t.Errorf("unsafe output path: %v", err)
			}
		}
		if err := im.Write(filepath.Join(t.TempDir(), "out")); err != nil {
			t.Logf("write: %v", err)
		}
	})
}

func TestCurseForgeMemory(t *testing.T) {
	for value, want := range map[string]struct {
		memory   int
		warnings int
	}{
		"8196": {memory: 8196}, "0": {}, "null": {}, `"lots"`: {warnings: 1}, "-5": {warnings: 1}, "1.5": {warnings: 1}, "{}": {warnings: 1}, "99999999": {warnings: 1},
	} {
		text := strings.Replace(cfManifestJSON("neoforge-21.1.1", "1.21.1", "overrides"), `"modLoaders"`, `"recommendedRam":`+value+`,"modLoaders"`, 1)
		im := imported(t, makeZip(t, file("manifest.json", text)), newFixtures(t).options(t))
		source, m, _ := written(t, im)
		if m.Java.Client.Memory != want.memory || len(im.Warnings) != want.warnings || (m.Format == 3) != (want.memory != 0) {
			t.Errorf("%s: %+v, warnings %+v\n%s", value, m.Java, im.Warnings, source)
		}
	}
}

// TestLoadersInAndOut: a pack keeps its loader through both formats.
func TestLoadersInAndOut(t *testing.T) {
	for name, version := range map[string]string{"fabric": "0.20.1", "quilt": "0.30.2"} {
		o := tablePack(t)
		o.Manifest.Mods, o.Lock.Entries = nil, map[string]lock.Entry{}
		o.Manifest.Loader = model.Loader{Name: name, Version: version}
		o.Lock.Loader = o.Manifest.Loader
		for target, want := range map[Target]string{TargetModrinth: `"` + name + `-loader": "` + version + `"`, TargetCurseForge: `"id": "` + name + `-` + version + `"`} {
			o.Target = target
			report, files, _ := export(t, o)
			if all := files["modrinth.index.json"] + files["manifest.json"]; !strings.Contains(all, want) {
				t.Errorf("%s lacks %s", all, want)
			}
			if im := imported(t, report.Output, newFixtures(t).options(t)); im.Manifest.Loader != o.Manifest.Loader || im.Lock.Loader != o.Manifest.Loader {
				t.Errorf("%s came back as %+v", name, im.Manifest.Loader)
			}
		}
	}
}
