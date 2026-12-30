package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/model"
)

// outside writes a jar outside the pack and returns its path.
func (w *world) outside(name string, data []byte) string {
	w.t.Helper()
	path := filepath.Join(w.t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		w.t.Fatal(err)
	}
	return path
}

func (w *world) addFiles(o AddOptions) (AddResult, []model.Warning) {
	w.t.Helper()
	w.restart()
	res, warnings, err := w.d.Add(context.Background(), w.dir, o)
	if err != nil {
		w.t.Fatal(err)
	}
	return res, warnings
}

func TestAddRecognisesJars(t *testing.T) {
	w := standard(t)
	way := makeJar(t, "waystones", "1") // needs balm
	w.release(model.Modrinth, mrWay, "2.0", makeJar(t, "waystones", "2"), requires(mrBalm))
	res, warnings := w.addFiles(AddOptions{Refs: []string{w.outside("renamed.jar", way), w.outside("mine.jar", makeJar(t, "mine", "1"))}})
	if len(warnings) != 0 || len(res.Entries) != 2 {
		t.Fatalf("add = %+v, %v", res, warnings)
	}
	l := w.pack().Lock
	// The file given, not the newest one, and without a pin.
	e := l.Entries["waystones"]
	if e.Source != model.Modrinth || e.Version != "1.0" || e.Request == nil || e.Request.Pin != "" || !slices.Equal(e.Dependencies, []string{"balm"}) {
		t.Fatalf("waystones = %+v", e)
	}
	if text := w.read("packdex.toml"); !strings.Contains(text, "waystones = {}") || w.read("jars/renamed.jar") != "" {
		t.Fatalf("manifest = %s", text)
	}
	if l.Entries["mine"].Source != model.Local || w.read("jars/mine.jar") == "" {
		t.Fatalf("mine = %+v", l.Entries["mine"])
	}
	// So it can be updated.
	if up, _, err := w.d.Update(context.Background(), w.dir, []string{"waystones"}, false, false); err != nil || len(up.Changes) != 1 || up.Changes[0].To != "2.0" {
		t.Fatalf("update = %+v, %v", up, err)
	}
	// The same project again changes nothing.
	before := w.both()
	if res, _ := w.addFiles(AddOptions{Refs: []string{w.outside("again.jar", way)}}); res.Entries[0].Status != StatusPresent || w.both() != before {
		t.Fatalf("again = %+v", res)
	}
	// A dependency becomes an entry of its own.
	if res, _ := w.addFiles(AddOptions{Refs: []string{w.outside("balm.jar", makeJar(t, "balm", "1"))}}); res.Entries[0].Status != StatusPromoted {
		t.Fatalf("balm = %+v", res)
	}
}

func TestAddRecognisesCurseForgeAndChannel(t *testing.T) {
	w := standard(t)
	only := makeJar(t, "cfonly", "1")
	// A fingerprint alone does not make it the same file.
	path := w.outside("cfonly.jar", only)
	hashes, _, err := jar.HashFile(path)
	if err != nil {
		t.Fatal(err)
	}
	w.cf.releases[cfOnly][0].File.Hashes.Fingerprint = hashes.Fingerprint
	size := w.cf.releases[cfOnly][0].File.Size
	w.cf.releases[cfOnly][0].File.Size++
	o := AddOptions{Refs: []string{path}, DryRun: true}
	if res, _ := w.addFiles(o); res.Entries[0].Source != model.Local {
		t.Fatalf("other size = %+v", res)
	}
	w.cf.releases[cfOnly][0].File.Size = size
	w.cf.releases[cfOnly][0].Channel = model.ChannelBeta
	o.DryRun = false
	w.addFiles(o)
	if e := w.pack().Lock.Entries["cfonly"]; e.Source != model.CurseForge || e.Request.Channel != model.ChannelBeta || e.Request.Pin != "" {
		t.Fatalf("cfonly = %+v", e)
	}
}

func TestAddKeepsJarsLocal(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(w *world, o *AddOptions)
		warns  bool
	}{
		"asked for":           {func(_ *world, o *AddOptions) { o.Source = model.Local }, false},
		"offline":             {func(w *world, _ *AddOptions) { w.mr.down = codedErr(model.CodeNetwork) }, true},
		"other minecraft":     {func(w *world, _ *AddOptions) { w.mr.releases[mrJEI][0].Minecraft = []string{"1.20.4"} }, true},
		"other type":          {func(_ *world, o *AddOptions) { o.Type = model.TypeShader }, false},
		"may not be shared":   {func(w *world, _ *AddOptions) { w.mr.releases[mrJEI][0].File.Distribution = new(bool) }, true},
		"project has no type": {func(w *world, _ *AddOptions) { p := w.mr.projects[mrJEI]; p.Type = ""; w.mr.projects[mrJEI] = p }, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := standard(t)
			delete(w.d.Platforms, model.CurseForge)
			o := AddOptions{Refs: []string{w.outside("jei.jar", makeJar(t, "jei", "1"))}}
			tt.change(w, &o)
			res, warnings := w.addFiles(o)
			if res.Entries[0].Source != model.Local || w.read("jars/jei.jar") == "" || (len(warnings) > 0) != tt.warns {
				t.Fatalf("add = %+v, %v", res, warnings)
			}
			// It stays local when it is given again.
			w.mr.down = nil
			w.restart()
			before := w.both()
			if res, _ := w.addFiles(AddOptions{Refs: []string{filepath.Join(w.dir, "jars", "jei.jar")}}); res.Entries[0].Status != StatusPresent || w.both() != before {
				t.Fatalf("again = %+v", res)
			}
		})
	}
}

func TestAddRecognisedForAcceptedMinecraft(t *testing.T) {
	w := standard(t)
	w.write("packdex.toml", []byte(strings.Replace(strings.Replace(header, "format = 1", "format = 2", 1), "minecraft = \"1.21.1\"\n", "minecraft = \"1.21.1\"\naccept_minecraft = [\"1.21\"]\n", 1)))
	w.mr.releases[mrJEI][0].Minecraft = []string{"1.21"}
	delete(w.d.Platforms, model.CurseForge)
	w.addFiles(AddOptions{Refs: []string{w.outside("jei.jar", makeJar(t, "jei", "1"))}})
	if e := w.pack().Lock.Entries["jei"]; e.Source != model.Modrinth || e.Minecraft != "1.21" {
		t.Fatalf("jei = %+v", e)
	}
}
