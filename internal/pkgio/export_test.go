package pkgio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

func record(t *testing.T, source model.Source, filename string) model.FileRef {
	t.Helper()
	data := content(filename)
	h := hashesOf(t, data)
	var ref model.FileRef
	ref.Source, ref.Filename, ref.Size = source, filename, int64(len(data))
	ref.Hashes.SHA512 = h.SHA512
	switch source {
	case model.Modrinth:
		ref.ProjectID, ref.FileID, ref.Hashes.SHA1 = "AAAAAAAA", "BBBBBBBB", h.SHA1
		ref.URL = "https://cdn.modrinth.com/data/AAAAAAAA/versions/BBBBBBBB/" + filename
	case model.CurseForge:
		ref.ProjectID, ref.FileID = "1001", "2002"
	case model.GitHub:
		ref.Repo, ref.Tag = "owner/repo", "v1"
		ref.URL = "https://github.com/owner/repo/releases/download/v1/" + filename
	case model.URL:
		ref.URL = "https://example.org/dl/" + filename + "?token=secret"
	case model.Local:
		ref.Path = "jars/" + filename
	}
	return ref
}

func lockEntry(name string, pairing model.Pairing, refs ...model.FileRef) lock.Entry {
	files := map[model.Source]model.FileRef{}
	for _, r := range refs {
		files[r.Source] = r
	}
	return lock.Entry{
		Type: model.TypeMod, Name: name, Version: "1", Side: model.SideBoth, Source: refs[0].Source,
		Request: &manifest.Request{}, Dependencies: []string{}, ModDexID: 0, License: "MIT",
		Pairing: pairing, Files: files,
	}
}

// tablePack has one entry per row of the export table (PLAN, Mixed-source packs).
func tablePack(t *testing.T) ExportOptions {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"files/common/config/a.txt":        "common a",
		"files/common/config/b.txt":        "common b",
		"files/common/.gitkeep":            "",
		"files/client/config/b.txt":        "client b",
		"files/server/server.properties":   "server",
		"files/server/config/a.txt":        "server a",
		"files/client/options.txt":         "options",
		"files/client/.DS_Store":           "junk",
		"jars/local.jar":                   string(content("local.jar")),
		"files/common/config/Thumbs.db":    "junk",
		"files/common/kubejs/with sp.js":   "js",
		"files/common/config/unicode-é.js": "js",
	})
	paired := record(t, model.CurseForge, "paired.jar")
	paired.ProjectID, paired.FileID = "3003", "4004"
	entries := map[string]lock.Entry{
		"paired": lockEntry("Paired", model.PairSHA1, record(t, model.Modrinth, "paired.jar"), paired),
		"mr":     lockEntry("Modrinth <only>", model.PairNone, record(t, model.Modrinth, "mr.jar")),
		"cf":     lockEntry("CurseForge", model.PairNone, record(t, model.CurseForge, "cf.jar")),
		"gh":     lockEntry("GitHub", model.PairNone, record(t, model.GitHub, "gh mod.jar")),
		"url":    lockEntry("URL", model.PairNone, record(t, model.URL, "url.jar")),
		"local":  lockEntry("Local", model.PairNone, record(t, model.Local, "local.jar")),
	}
	mods := map[string]manifest.Entry{}
	for key := range entries {
		mods[key] = manifest.Entry{}
	}
	return ExportOptions{
		Manifest: &manifest.Manifest{
			Format: 1, Name: "My Pack!", Version: "0.1.0", Summary: "Sum", Authors: []string{"A", "B"}, License: "",
			Minecraft: "1.21.1", Loader: model.Loader{Name: "neoforge", Version: "21.1.200"}, Targets: nil, Prefer: nil,
			Mods: mods, ResourcePacks: nil, Shaders: nil,
		},
		Lock:    &lock.Lock{Minecraft: "1.21.1", Loader: model.Loader{Name: "neoforge", Version: "21.1.200"}, Entries: entries},
		PackDir: dir, Fetcher: newFetcher(t), Target: TargetModrinth, OutDir: "", Strict: false, Check: false,
	}
}

// golden compares bytes; run with UPDATE_GOLDEN=1 after an intended change.
func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("UPDATE_GOLDEN") != "" {
		writeFiles(t, "testdata", map[string]string{name: string(got)})
	}
	want, err := os.ReadFile(path) //nolint:gosec // a golden file of this package
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the golden file", name)
	}
}

func export(t *testing.T, o ExportOptions) (Report, map[string]string, []byte) {
	t.Helper()
	report, err := Export(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(report.Output)
	if err != nil {
		t.Fatal(err)
	}
	return report, readZip(t, report.Output), data
}

func TestExportTable(t *testing.T) {
	// Each cell: true when the file is bundled, false when referenced.
	cells := []struct {
		key, file                  string
		mrpack, curseforge, server bool
	}{
		{key: "paired", file: "paired.jar", mrpack: false, curseforge: false, server: true},
		{key: "mr", file: "mr.jar", mrpack: false, curseforge: true, server: true},
		{key: "cf", file: "cf.jar", mrpack: true, curseforge: false, server: true},
		{key: "gh", file: "gh mod.jar", mrpack: false, curseforge: true, server: true},
		{key: "url", file: "url.jar", mrpack: true, curseforge: true, server: true},
		{key: "local", file: "local.jar", mrpack: true, curseforge: true, server: true},
	}
	targets := map[Target]string{
		TargetModrinth:   "my-pack-0.1.0-modrinth.mrpack",
		TargetCurseForge: "my-pack-0.1.0-curseforge.zip",
		TargetServer:     "my-pack-0.1.0-server.zip",
	}
	for target, name := range targets {
		t.Run(string(target), func(t *testing.T) {
			o := tablePack(t)
			o.Target = target
			report, files, raw := export(t, o)
			if filepath.Base(report.Output) != name || filepath.Base(filepath.Dir(report.Output)) != "dist" {
				t.Fatalf("output %s", report.Output)
			}
			golden(t, string(target)+".golden.zip", raw)
			bundledFile, err := os.ReadFile(filepath.Join(filepath.Dir(report.Output), "bundled.md"))
			if err != nil {
				t.Fatal(err)
			}
			golden(t, string(target)+".bundled.md", bundledFile)

			var bundled []string
			for _, b := range report.Bundled {
				bundled = append(bundled, b.Key)
			}
			prefix := map[Target]string{TargetModrinth: "overrides/", TargetCurseForge: "overrides/", TargetServer: ""}[target]
			for _, c := range cells {
				want := map[Target]bool{TargetModrinth: c.mrpack, TargetCurseForge: c.curseforge, TargetServer: c.server}[target]
				_, inZip := files[prefix+"mods/"+c.file]
				if inZip != want || slices.Contains(bundled, c.key) != want {
					t.Errorf("%s: in zip %v, listed %v, want %v", c.key, inZip, slices.Contains(bundled, c.key), want)
				}
			}
			for _, data := range files {
				if strings.Contains(data, o.PackDir) {
					t.Error("a local path leaked into the export")
				}
			}
			again, _, rawAgain := export(t, o)
			if again.Output != report.Output || !bytes.Equal(raw, rawAgain) {
				t.Error("a second export differs")
			}
		})
	}
}

func TestExportContents(t *testing.T) {
	o := tablePack(t)
	_, files, _ := export(t, o)
	var index mrIndex
	if err := json.Unmarshal([]byte(files["modrinth.index.json"]), &index); err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, f := range index.Files {
		urls = append(urls, f.Downloads...)
		if len(f.Hashes.SHA1) != 40 || len(f.Hashes.SHA512) != 128 || f.FileSize == 0 {
			t.Errorf("%s: incomplete hashes", f.Path)
		}
	}
	want := []string{
		"https://github.com/owner/repo/releases/download/v1/gh%20mod.jar",
		"https://cdn.modrinth.com/data/AAAAAAAA/versions/BBBBBBBB/mr.jar",
		"https://cdn.modrinth.com/data/AAAAAAAA/versions/BBBBBBBB/paired.jar",
	}
	if !slices.Equal(urls, want) {
		t.Errorf("downloads %v", urls)
	}
	if files["client-overrides/config/b.txt"] != "client b" || files["server-overrides/config/a.txt"] != "server a" {
		t.Error("side folders are not mapped")
	}
	if _, ok := files["overrides/.gitkeep"]; ok {
		t.Error("ignored file exported")
	}

	o.Target = TargetCurseForge
	_, files, _ = export(t, o)
	if files["overrides/config/b.txt"] != "client b" || files["overrides/server.properties"] != "" {
		t.Error("CurseForge overrides are common plus client")
	}
	if !strings.Contains(files["modlist.html"], "Modrinth &lt;only&gt;") || strings.Contains(files["modlist.html"], "secret") {
		t.Errorf("modlist: %s", files["modlist.html"])
	}

	o.Target = TargetServer
	_, files, _ = export(t, o)
	if files["config/a.txt"] != "server a" || files["config/b.txt"] != "common b" || files["options.txt"] != "" || files["bundled.md"] == "" {
		t.Errorf("server pack: %v", sortedKeys(files))
	}
}

func TestExportSidesAndOptional(t *testing.T) {
	o := tablePack(t)
	off := false
	o.Manifest.Mods["paired"] = manifest.Entry{Side: model.SideClient, Optional: true, Default: &off}
	o.Manifest.Mods["mr"] = manifest.Entry{Side: model.SideServer}
	o.Manifest.Mods["local"] = manifest.Entry{Side: model.SideClient, Optional: true}

	report, files, _ := export(t, o)
	var index mrIndex
	if err := json.Unmarshal([]byte(files["modrinth.index.json"]), &index); err != nil {
		t.Fatal(err)
	}
	envs := map[string]mrEnv{}
	for _, f := range index.Files {
		envs[f.Path] = *f.Env
	}
	if envs["mods/paired.jar"] != (mrEnv{Client: "optional", Server: "unsupported"}) || envs["mods/mr.jar"] != (mrEnv{Client: "unsupported", Server: "required"}) {
		t.Errorf("env %v", envs)
	}
	if _, ok := files["client-overrides/mods/local.jar"]; !ok {
		t.Error("client-side bundled jar is not in client-overrides")
	}
	if !hasWarning(report, WarnOptionalBundled, "local") {
		t.Errorf("warnings %v", report.Warnings)
	}

	o.Target = TargetCurseForge
	_, files, _ = export(t, o)
	var m cfManifest
	if err := json.Unmarshal([]byte(files["manifest.json"]), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Files) != 2 || m.Files[0].Required == m.Files[1].Required {
		t.Errorf("files %v", m.Files)
	}
	if _, ok := files["overrides/mods/mr.jar"]; ok {
		t.Error("server-only entry in a CurseForge zip")
	}

	o.Target = TargetServer
	_, files, _ = export(t, o)
	if _, ok := files["mods/paired.jar"]; ok {
		t.Error("client-only entry in the server pack")
	}
}

func hasWarning(r Report, code model.Code, key string) bool {
	return slices.ContainsFunc(r.Warnings, func(w model.Warning) bool { return w.Code == code && slices.Contains(w.Entries, key) })
}

func TestExportServerModsOnClient(t *testing.T) {
	for _, on := range []bool{false, true} {
		o := tablePack(t)
		e := o.Lock.Entries["mr"]
		e.Side = model.SideServer
		o.Lock.Entries["mr"] = e
		o.Manifest.ServerModsOnClient = on

		_, files, _ := export(t, o)
		var index mrIndex
		if err := json.Unmarshal([]byte(files["modrinth.index.json"]), &index); err != nil {
			t.Fatal(err)
		}
		want := mrEnv{Client: "unsupported", Server: "required"}
		if on {
			want.Client = "required"
		}
		found := false
		for _, f := range index.Files {
			if f.Path == "mods/mr.jar" {
				found = *f.Env == want
			}
		}
		if !found {
			t.Errorf("on=%v: mr.jar does not have env %v", on, want)
		}

		o.Target = TargetCurseForge
		_, files, _ = export(t, o)
		if _, ok := files["overrides/mods/mr.jar"]; ok != on {
			t.Errorf("on=%v: in the CurseForge zip: %v", on, ok)
		}
	}
}

func TestExportBlockedStrictAndCheck(t *testing.T) {
	no, yes := false, true
	o := tablePack(t)
	e := o.Lock.Entries["url"]
	e.License = "LicenseRef-All-Rights-Reserved"
	o.Lock.Entries["url"] = e
	cf := o.Lock.Entries["cf"]
	ref := cf.Files[model.CurseForge]
	ref.Distribution = &no
	cf.Files[model.CurseForge] = ref

	for _, check := range []bool{false, true} {
		o.Check = check
		fetcher := newFetcher(t)
		o.Fetcher = fetcher
		report, err := Export(context.Background(), o)
		var coded *model.Error
		if !errors.As(err, &coded) || coded.Code != model.CodeBundleBlocked || !slices.Equal(coded.Entries, []string{"cf", "url"}) {
			t.Fatalf("check=%v: %v", check, err)
		}
		if len(report.Blocked) != 2 || len(fetcher.asked) != 0 {
			t.Errorf("blocked %v, fetched %v", report.Blocked, fetcher.asked)
		}
		if _, err := os.Stat(filepath.Join(o.PackDir, "dist")); !os.IsNotExist(err) {
			t.Error("something was written")
		}
	}

	o.Manifest.Mods["cf"] = manifest.Entry{Redistribute: &yes}
	o.Manifest.Mods["url"] = manifest.Entry{Redistribute: &yes}
	paired := o.Lock.Entries["paired"]
	paired.Pairing = model.PairSize
	o.Lock.Entries["paired"] = paired
	gh := o.Lock.Entries["gh"]
	gh.License = ""
	o.Lock.Entries["gh"] = gh
	o.Target, o.Check, o.Strict = TargetCurseForge, true, true
	report, err := Export(context.Background(), o)
	if model.CodeOf(err) != model.CodeStrict || !hasWarning(report, WarnPairing, "paired") || !hasWarning(report, WarnBundled, "gh") {
		t.Fatalf("strict: %v %v", err, report.Warnings)
	}
	o.Strict = false
	if report, err = Export(context.Background(), o); err != nil || report.Output != "" || len(report.Bundled) == 0 {
		t.Fatalf("check: %v %v", err, report)
	}
}

func TestExport1201(t *testing.T) {
	o := tablePack(t)
	o.Manifest.Minecraft, o.Lock.Minecraft = "1.20.1", "1.20.1"
	o.Manifest.Loader.Version = "47.1.106"
	o.Target, o.Strict = TargetCurseForge, true
	if err := os.Remove(filepath.Join(o.PackDir, "files", "client", "options.txt")); err != nil {
		t.Fatal(err)
	}
	for key := range o.Lock.Entries {
		if key != "paired" && key != "cf" {
			delete(o.Lock.Entries, key)
		}
	}
	report, files, _ := export(t, o)
	if !strings.Contains(files["manifest.json"], `"neoforge-47.1.106"`) || len(report.Warnings) != 1 || report.Warnings[0].Code != WarnLoaderID {
		t.Errorf("warnings %v", report.Warnings)
	}
}

func TestExportFailures(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, o *ExportOptions)
		code  model.Code
	}{
		{name: "unknown target", code: model.CodeUsage, setup: func(_ *testing.T, o *ExportOptions) { o.Target = "zip" }},
		{name: "file over entry", code: model.CodeConflict, setup: func(t *testing.T, o *ExportOptions) {
			writeFiles(t, o.PackDir, map[string]string{"files/common/mods/MR.jar": "x"})
		}},
		{name: "symlink", code: model.CodeUnsafePath, setup: func(t *testing.T, o *ExportOptions) {
			if err := os.Symlink("/etc/hostname", filepath.Join(o.PackDir, "files", "common", "link")); err != nil {
				t.Skip(err)
			}
		}},
		{name: "same path twice", code: model.CodeConflict, setup: func(t *testing.T, o *ExportOptions) {
			o.Lock.Entries["other"] = lockEntry("Other", model.PairNone, record(t, model.Modrinth, "Mr.jar"))
		}},
		{name: "unsafe file name", code: model.CodeUnsafePath, setup: func(t *testing.T, o *ExportOptions) {
			o.Lock.Entries["bad"] = lockEntry("Bad", model.PairNone, record(t, model.Modrinth, "../x.jar"))
		}},
		{name: "download fails", code: model.CodeNetwork, setup: func(t *testing.T, o *ExportOptions) {
			f := newFetcher(t)
			f.err = &model.Error{Code: model.CodeNetwork, Message: "down", Hint: "", Entries: nil, Err: nil}
			o.Fetcher = f
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := tablePack(t)
			tt.setup(t, &o)
			report, err := Export(context.Background(), o)
			if model.CodeOf(err) != tt.code || report.Output != "" {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestEncodeURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/o/r/releases/download/v1+2/a b[1].jar": "https://github.com/o/r/releases/download/v1+2/a%20b%5B1%5D.jar",
		"https://cdn.modrinth.com/a%20b%2B.jar":                    "https://cdn.modrinth.com/a%20b%2B.jar",
		"https://example.org/é%zz?q=a b":                           "https://example.org/%C3%A9%25zz?q=a%20b",
		"https://example.org":                                      "https://example.org",
	} {
		if got := encodeURL(in); got != want {
			t.Errorf("%s: got %s", in, got)
		}
	}
}

func TestExportRecommendsMemory(t *testing.T) {
	o := tablePack(t)
	o.Target, o.ClientMemory = TargetCurseForge, 8192
	_, files, _ := export(t, o)
	if text := files["manifest.json"]; !strings.Contains(text, `"recommendedRam": 8192`) {
		t.Error(text)
	}
	o.ClientMemory = 0
	_, files, _ = export(t, o)
	if text := files["manifest.json"]; strings.Contains(text, "recommendedRam") {
		t.Error(text)
	}
}

// A start script must still start after it went through a zip.
func TestExportKeepsExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
	o := tablePack(t)
	writeFiles(t, o.PackDir, map[string]string{"files/server/start.sh": "#!/bin/sh\n"})
	if err := os.Chmod(filepath.Join(o.PackDir, "files", "server", "start.sh"), 0o700); err != nil { //nolint:gosec // the bit under test
		t.Fatal(err)
	}
	for target, script := range map[Target]string{TargetServer: "start.sh", TargetModrinth: "server-overrides/start.sh"} {
		o.Target = target
		report, _, _ := export(t, o)
		for name, mode := range zipModes(t, report.Output) {
			want := os.FileMode(0o644)
			if name == script {
				want = 0o755
			}
			if mode != want {
				t.Errorf("%s: %s has mode %v, want %v", target, name, mode, want)
			}
		}
	}
}
