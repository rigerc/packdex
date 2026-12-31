package pkgio

import (
	"bytes"
	"context"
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

// archivePack is tablePack with its two files on disk: an entry of each source and
// each pairing, a pin, a dependency, an optional entry and comments.
func archivePack(t *testing.T) ExportOptions {
	t.Helper()
	o := tablePack(t)
	entries := o.Lock.Entries
	pair := func(key string, pairing model.Pairing) {
		mr, cf := record(t, model.Modrinth, key+".jar"), record(t, model.CurseForge, key+".jar")
		entries[key] = lockEntry(key, pairing, cf, mr)
	}
	pair("exact", model.PairFingerprint)
	pair("sized", model.PairSize)
	pair("chosen", model.PairManual)
	pending := lockEntry("pending", model.PairPending, record(t, model.Modrinth, "pending.jar"))
	entries["pending"] = pending
	library := lockEntry("library", model.PairNone, record(t, model.Modrinth, "library.jar"))
	library.Request = nil
	entries["library"] = library
	gh := entries["gh"].Files[model.GitHub]
	gh.URL = encodeURL(gh.URL)
	entries["gh"].Files[model.GitHub] = gh
	no := false
	blocked := record(t, model.CurseForge, "blocked.jar")
	blocked.Distribution = &no
	entries["blocked"] = lockEntry("blocked", model.PairNone, blocked)

	src := `# keep this comment
format = 1
name = "My Pack!"
version = "0.1.0"
minecraft = "1.21.1"
[loader]
name = "neoforge"
version = "21.1.200"
[mods]
mr = { optional = true, default = false } # and this one
paired = { pin = "1" }
`
	for _, key := range sortedKeys(entries) {
		e := entries[key]
		var rule string
		switch {
		case key == "mr", key == "paired", key == "library":
			continue
		case e.Source == model.CurseForge:
			rule = `source = "curseforge"`
		case e.Source == model.GitHub:
			rule = `source = "github", repo = "owner/repo", tag = "v1"`
		case e.Source == model.URL:
			rule = `source = "url", url = "` + e.File().URL + `", sha512 = "` + e.File().Hashes.SHA512 + `"`
		case e.Source == model.Local:
			rule = `source = "local", path = "jars/local.jar"`
		}
		src += key + " = { " + rule + " }\n"
	}
	m, err := manifest.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	for key, e := range entries {
		if key != "library" {
			rule, _, _ := m.Find(key)
			request := rule.Request
			e.Request = &request
		} else {
			e.Request = nil
		}
		if key == "paired" {
			e.Dependencies = []string{"library"}
		}
		entries[key] = e
	}
	data, err := lock.Encode(o.Lock)
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, o.PackDir, map[string]string{
		manifest.Filename: src, lock.Filename: string(data),
		"README.md": "not part of it", "jars/unused.jar": "x", ".packdex/local.toml": "format = 1\n",
	})
	o.Manifest, o.Target = m, TargetPackdex
	return o
}

func wantCode(t *testing.T, err error, code model.Code) {
	t.Helper()
	if err == nil || model.CodeOf(err) != code {
		t.Errorf("error %v, want %s", err, code)
	}
}

func readPack(t *testing.T, name string) *Imported {
	t.Helper()
	im, err := ReadPack(name, Limits{Files: 0, TotalSize: 0, Ratio: 0})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = im.Close() })
	return im
}

func TestPackdexArchive(t *testing.T) {
	o := archivePack(t)
	o.Lock.Entries["mr"] = func() lock.Entry { e := o.Lock.Entries["mr"]; e.License = "only in memory"; return e }()
	report, files, raw := export(t, o)
	if filepath.Base(report.Output) != "my-pack-0.1.0-packdex.zip" {
		t.Errorf("output %s", report.Output)
	}
	golden(t, "packdex.golden.zip", raw)
	want := []string{
		"files/client/config/b.txt", "files/client/options.txt", "files/common/config/a.txt", "files/common/config/b.txt",
		"files/common/config/unicode-é.js", "files/common/kubejs/with sp.js", "files/server/config/a.txt",
		"files/server/server.properties", "jars/local.jar", "packdex.lock", "packdex.toml",
	}
	if got := sortedKeys(files); !slices.Equal(got, want) {
		t.Errorf("archive holds %v", got)
	}
	if len(report.Bundled) != 1 || report.Bundled[0].File != "jars/local.jar" {
		t.Errorf("bundled %+v", report.Bundled)
	}
	if len(report.Warnings) != 1 || report.Warnings[0].Code != WarnBundled {
		t.Errorf("warnings %+v", report.Warnings)
	}
	if !slices.Equal(report.NeedsKey, []string{"cf", "chosen", "sized"}) || !slices.Equal(report.Manual, []string{"blocked"}) {
		t.Errorf("needs key %v, manual %v", report.NeedsKey, report.Manual)
	}
	if _, _, again := export(t, o); !bytes.Equal(raw, again) {
		t.Error("a second export differs")
	}
}

// What comes out of an archive is the pack that went in, and it exports to both
// platforms as the original does. ImportOptions has no platform to ask.
func TestPackdexRoundTrip(t *testing.T) {
	o := archivePack(t)
	script := filepath.Join(o.PackDir, "files", "server", "start.sh")
	writeFiles(t, o.PackDir, map[string]string{"files/server/start.sh": "#!/bin/sh\n"})
	if err := os.Chmod(script, 0o700); err != nil { //nolint:gosec // the bit under test
		t.Fatal(err)
	}
	report, _, _ := export(t, o)
	var none ImportOptions
	im, err := Import(context.Background(), report.Output, none)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = im.Close() }()
	dir := filepath.Join(t.TempDir(), "copy")
	if err := im.Write(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"packdex.toml", "packdex.lock", "jars/local.jar", "files/client/options.txt", "files/server/start.sh"} {
		before, err := os.ReadFile(filepath.Join(o.PackDir, name)) //nolint:gosec // the test's own folder
		if err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // the test's own folder
		if err != nil || !bytes.Equal(before, after) {
			t.Errorf("%s changed: %v", name, err)
		}
	}
	for _, name := range []string{"README.md", "jars/unused.jar", ".packdex"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s was taken over: %v", name, err)
		}
	}
	if info, err := os.Stat(filepath.Join(dir, "files", "server", "start.sh")); err != nil || runtime.GOOS != "windows" && info.Mode()&0o100 == 0 {
		t.Errorf("start.sh is not executable: %v", err)
	}

	// Both platforms' records survived.
	yes := true
	for _, target := range []Target{TargetModrinth, TargetCurseForge} {
		first, second := o, o
		first.Target, second.Target = target, target
		second.PackDir, second.Manifest, second.Lock = dir, im.Manifest, im.Lock
		for _, m := range []*manifest.Manifest{first.Manifest, second.Manifest} {
			rule := m.Mods["blocked"]
			rule.Redistribute = &yes
			m.Mods["blocked"] = rule
		}
		_, _, want := export(t, first)
		if _, _, got := export(t, second); !bytes.Equal(want, got) {
			t.Errorf("the %s export of the copy differs", target)
		}
	}
}

func TestPackdexExportRules(t *testing.T) {
	no := false
	o := archivePack(t)
	rule := o.Manifest.Mods["local"]
	rule.Redistribute = &no
	o.Manifest.Mods["local"] = rule
	_, err := Export(context.Background(), o)
	wantCode(t, err, model.CodeBundleBlocked)

	o = archivePack(t)
	o.Strict = true
	_, err = Export(context.Background(), o)
	wantCode(t, err, model.CodeStrict)

	// A client and a server entry may use one path, and two entries one jar.
	o = archivePack(t)
	twin := o.Lock.Entries["local"]
	o.Lock.Entries["twin"] = twin
	client, server := o.Manifest.Mods["local"], o.Manifest.Mods["local"]
	client.Side, server.Side = model.SideClient, model.SideServer
	o.Manifest.Mods["local"], o.Manifest.Mods["twin"] = client, server
	if _, err := Export(context.Background(), o); err != nil {
		t.Error(err)
	}

	// Import limits how much a file may shrink. An export stays below it.
	o = archivePack(t)
	big := strings.Repeat("0", 3<<20)
	writeFiles(t, o.PackDir, map[string]string{"files/common/config/big.json": big})
	report, files, _ := export(t, o)
	if files["files/common/config/big.json"] != big {
		t.Error("the large file changed")
	}
	readPack(t, report.Output)
}

func TestCheckReadable(t *testing.T) {
	if err := checkReadable(make([]zipEntry, maxFiles)); err != nil {
		t.Error(err)
	}
	wantCode(t, checkReadable(make([]zipEntry, maxFiles+1)), model.CodeConflict)
	sparse := filepath.Join(t.TempDir(), "sparse")
	f, err := os.Create(sparse) //nolint:gosec // the test's own folder
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxTotal/2 + 1); err != nil {
		t.Skip(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	wantCode(t, checkReadable([]zipEntry{fileEntry("a", sparse), fileEntry("b", sparse)}), model.CodeConflict)
	if checkReadable([]zipEntry{fileEntry("a", sparse+"-missing")}) == nil {
		t.Error("a missing file was accepted")
	}
}

func TestReadPackRefuses(t *testing.T) {
	o := archivePack(t)
	report, files, _ := export(t, o)
	with := func(change map[string]string) string {
		var list []zipFile
		for _, name := range sortedKeys(files) {
			if _, ok := change[name]; !ok {
				list = append(list, file(name, files[name]))
			}
		}
		for _, name := range sortedKeys(change) {
			if change[name] != "" {
				list = append(list, file(name, change[name]))
			}
		}
		return makeZip(t, list...)
	}
	inFolder := func(prefixes []string, extra ...zipFile) string {
		list := extra
		for _, prefix := range prefixes {
			for _, name := range sortedKeys(files) {
				list = append(list, file(prefix+name, files[name]))
			}
		}
		return makeZip(t, list...)
	}
	newer := strings.Replace(files["packdex.toml"], "format = 1", "format = 99", 1)
	stale := strings.Replace(files["packdex.toml"], "gh = ", "other = ", 1)
	tests := map[string]struct {
		archive string
		code    model.Code
	}{
		"newer format":       {with(map[string]string{"packdex.toml": newer}), model.CodeFormatTooNew},
		"bad manifest":       {with(map[string]string{"packdex.toml": "x"}), model.CodeManifestInvalid},
		"no lock":            {with(map[string]string{"packdex.lock": ""}), model.CodeLockStale},
		"bad lock":           {with(map[string]string{"packdex.lock": "{"}), model.CodeLockInvalid},
		"stale lock":         {with(map[string]string{"packdex.toml": stale}), model.CodeLockStale},
		"no local jar":       {with(map[string]string{"jars/local.jar": ""}), model.CodeImportInvalid},
		"other local jar":    {with(map[string]string{"jars/local.jar": "changed"}), model.CodeIntegrity},
		"local.toml":         {with(map[string]string{".packdex/local.toml": "format = 1"}), model.CodeUnsafePath},
		"wrapped local.toml": {inFolder([]string{"repo-main/"}, file("repo-main/.packdex/local.toml", "format = 1")), model.CodeUnsafePath},
		"escape":             {with(map[string]string{"files/common/../../x": "x"}), model.CodeUnsafePath},
		"link":               {inFolder([]string{""}, zipFile{name: "files/common/link", data: "/etc/passwd", mode: os.ModeSymlink | 0o777}), model.CodeUnsafePath},
		"workspace":          {inFolder([]string{"w/packs/a/", "w/packs/b/"}), model.CodeImportInvalid},
		"another format":     {makeZip(t, file("modrinth.index.json", "{}")), model.CodeImportInvalid},
		"a folder":           {o.PackDir, model.CodeImportInvalid},
		"missing":            {report.Output + "x", model.CodeImportInvalid},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ReadPack(tt.archive, Limits{Files: 0, TotalSize: 0, Ratio: 0})
			wantCode(t, err, tt.code)
		})
	}

	// As GitHub makes one of a repository, with files that are no part of the pack.
	im := readPack(t, inFolder([]string{"repo-main/"}, file("repo-main/README.md", "x"), file("repo-main/files/loose.txt", "x")))
	if len(im.Files) != len(files)-2 {
		t.Errorf("files %v", im.Files)
	}
	var none ImportOptions
	_, err := Import(context.Background(), o.PackDir, none)
	wantCode(t, err, model.CodeUsage)
}
