package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/pkgio"
	"github.com/rigerc/packdex/internal/userconfig"
)

// gapCatalog answers only Info.
type gapCatalog struct {
	catalog.Catalog
	license string
	err     error
	asked   *int
}

func (c gapCatalog) Info(_ context.Context, id catalog.Identity) (catalog.Info, error) {
	*c.asked++
	var info catalog.Info
	info.Identity, info.License = id, c.license
	return info, c.err
}

// gapPack is a pack with two CurseForge mods of unknown license.
func gapPack(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	manifest := "format = 1\nname = \"P\"\nversion = \"1\"\nminecraft = \"1.21.1\"\n" +
		"[loader]\nname = \"neoforge\"\nversion = \"21.1.1\"\n[mods]\na = {}\nb = {}\n"
	pack := gapOpen(t, dir, manifest)
	l := &lock.Lock{Minecraft: "1.21.1", Loader: pack.Manifest.Loader, Entries: map[string]lock.Entry{}}
	for _, key := range []string{"a", "b"} {
		var e lock.Entry
		var file model.FileRef
		file.Source, file.ProjectID, file.FileID, file.Filename, file.Size = model.CurseForge, map[string]string{"a": "11", "b": "12"}[key], "2", key+".jar", 3
		file.Hashes.SHA512 = strings.Repeat("ab", 64)
		entry := pack.Manifest.Mods[key]
		e.Type, e.Name, e.Version, e.Source, e.Side = model.TypeMod, key, "1", model.CurseForge, model.SideBoth
		e.Pairing, e.Files, e.Request = model.PairNone, map[model.Source]model.FileRef{model.CurseForge: file}, &entry.Request
		l.Entries[key] = e
	}
	data, err := lock.Encode(l)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, lock.Filename), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// gapOpen writes the manifest and opens the pack.
func gapOpen(t *testing.T, dir, manifest string) *Pack {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	pack, err := OpenPack(dir)
	if err != nil {
		t.Fatal(err)
	}
	return pack
}

func TestBundlingLicenseFromCatalog(t *testing.T) {
	down := &model.Error{Code: model.CodeNetwork, Message: "down", Hint: "", Entries: nil, Err: nil}
	missing := &model.Error{Code: model.CodeNotFound, Message: "none", Hint: "", Entries: nil, Err: nil}
	tests := map[string]struct {
		mode               catalog.Mode
		license            string
		err                error
		bundled, blocked   int
		reported           string
		primaryCalls, warn int
	}{
		"allowed":          {catalog.ModeAuto, "MIT", nil, 2, 0, "MIT", 2, 0},
		"reserved":         {catalog.ModeAuto, "All Rights Reserved", nil, 0, 2, "", 2, 0},
		"a name only":      {catalog.ModeAuto, "Polyform Shield 1.0.0", nil, 2, 0, "Polyform Shield 1.0.0", 2, 2},
		"not listed":       {catalog.ModeModDex, "", missing, 2, 0, "", 2, 2},
		"ModDex down":      {catalog.ModeModDex, "", down, 2, 0, "", 1, 2},
		"down, falls back": {catalog.ModeAuto, "", down, 2, 0, "", 2, 2},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := gapPack(t)
			var cfg userconfig.Config
			cfg.CacheDir = t.TempDir()
			d, err := NewDeps("test", cfg, "", Endpoints{ModDex: "", Modrinth: "", CurseForge: "", GitHub: "", Transport: nil})
			if err != nil {
				t.Fatal(err)
			}
			primary, fallback := 0, 0
			d.Catalog = catalog.NewAuto(
				gapCatalog{Catalog: nil, license: tt.license, err: tt.err, asked: &primary},
				gapCatalog{Catalog: nil, license: "", err: missing, asked: &fallback},
				catalog.AutoOptions{Mode: tt.mode, Timeout: 0, Sleep: nil},
			)
			before, err := os.ReadFile(filepath.Join(dir, lock.Filename)) //nolint:gosec // test file
			if err != nil {
				t.Fatal(err)
			}
			report, err := d.Export(context.Background(), ExportRequest{
				WorkDir: dir, Target: pkgio.TargetModrinth, Check: true, Strict: false, Progress: nil,
			})
			if (tt.blocked > 0) != (model.CodeOf(err) == model.CodeBundleBlocked) || (tt.blocked == 0 && err != nil) {
				t.Fatal(err)
			}
			if len(report.Bundled) != tt.bundled || len(report.Blocked) != tt.blocked || primary != tt.primaryCalls {
				t.Fatalf("report %+v, %d calls", report, primary)
			}
			if tt.bundled > 0 && report.Bundled[0].License != tt.reported {
				t.Errorf("license %q", report.Bundled[0].License)
			}
			unlicensed := 0
			for _, w := range report.Warnings {
				if w.Code == pkgio.WarnBundled {
					unlicensed++
				}
			}
			if unlicensed != tt.warn {
				t.Errorf("warnings %+v", report.Warnings)
			}
			after, err := os.ReadFile(filepath.Join(dir, lock.Filename)) //nolint:gosec // test file
			if err != nil || string(after) != string(before) {
				t.Errorf("the lock changed: %v", err)
			}
		})
	}
}
