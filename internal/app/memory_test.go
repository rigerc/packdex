package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/pkgio"
)

// shipMods puts small jars into files/client, so that the client's estimate is
// 3072 for a few and 3584 for 100.
func shipMods(t *testing.T, pack string, count int) {
	t.Helper()
	dir := filepath.Join(pack, "files", "client", "mods")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for n := range count {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("m%d.jar", n)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// memorySetup is a linked instance of a pack with 100 mods that sets no memory,
// on a computer with 32 GiB.
func memorySetup(t *testing.T, managed bool) launcherSetup {
	t.Helper()
	s := newLauncherSetup(t, &install.Launcher{Name: "prism", Instance: "inst", Managed: managed, Estimated: false, Java: nil})
	s.d.totalMemory = func() int { return 32768 }
	s.fake.createPath = s.game
	shipMods(t, s.pack, 100)
	return s
}

func create(t *testing.T, s launcherSetup, name string) (LauncherLinkResult, []model.Warning) {
	t.Helper()
	res, warnings, err := s.d.LauncherCreate(context.Background(), LauncherCreateRequest{WorkDir: s.pack, Launcher: "prism", Instance: name})
	if err != nil || res.Java == nil {
		t.Fatalf("%+v %v", res, err)
	}
	return res, warnings
}

func isEstimated(t *testing.T, s launcherSetup) bool {
	t.Helper()
	local, err := install.ReadLocal(s.pack)
	if err != nil {
		t.Fatal(err)
	}
	return local.Launcher.Estimated
}

func setMemory(t *testing.T, s launcherSetup, local bool, memory, minMemory *string) {
	t.Helper()
	if _, _, err := s.d.JavaSet(JavaSetRequest{Dir: s.pack, Side: model.SideClient, Local: local, Memory: memory, MinMemory: minMemory}); err != nil {
		t.Fatal(err)
	}
}

func TestPackContents(t *testing.T) {
	pack := t.TempDir()
	for name, size := range map[string]int{
		"common/mods/shared.jar": 10, "client/mods/shared.jar": 20, "client/mods/note.txt": 5, "client/mods/sub/deep.jar": 5,
		"client/resourcepacks/a.zip": 7, "server/mods/s.jar": 3, "client/shaderpacks/s.zip": 1,
	} {
		full := filepath.Join(pack, "files", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(typ model.Type, side model.Side, size int64) lock.Entry {
		file := fmt.Sprintf("%s-%s-%d", typ, side, size)
		if typ == model.TypeMod {
			file += ".jar"
		}
		return lock.Entry{Type: typ, Side: side, Source: model.Modrinth, Files: map[model.Source]model.FileRef{model.Modrinth: {Filename: file, Size: size}}}
	}
	off := false
	p := &Pack{Dir: pack, Manifest: &manifest.Manifest{Mods: map[string]manifest.Entry{
		"off": {Optional: true, Default: &off}, "moved": {Side: model.SideServer},
	}}, Lock: &lock.Lock{Entries: map[string]lock.Entry{
		"both": entry(model.TypeMod, model.SideBoth, 100), "client": entry(model.TypeMod, model.SideClient, 1000),
		"off": entry(model.TypeMod, model.SideBoth, 5000), "moved": entry(model.TypeMod, model.SideBoth, 10000),
		"pack": entry(model.TypeResourcePack, model.SideClient, 40),
	}}}
	client, err := packContents(p, model.SideClient)
	if err != nil || client.Mods != 3 || client.JarBytes != 1120 || client.ResourcePackBytes != 47 || !client.Shaders {
		t.Errorf("client %+v %v", client, err)
	}
	server, err := packContents(p, model.SideServer)
	if err != nil || server.Mods != 4 || server.JarBytes != 10113 || server.ResourcePackBytes != 0 || server.Shaders {
		t.Errorf("server %+v %v", server, err)
	}
}

func TestCreateWritesEstimate(t *testing.T) {
	s := memorySetup(t, false)
	res, warnings := create(t, s, "new")
	if len(warnings) != 0 || !res.Java.Updated || !res.Java.Estimated || res.Java.Memory != "3584M" ||
		s.fake.java.Settings.Memory != 3584 || javaRecord(t, s).Memory != 3584 || !isEstimated(t, s) {
		t.Fatalf("%+v %+v %+v", res.Java, warnings, s.fake.java)
	}
	s.fake.instances[0].Name = "new"

	// play leaves the estimate as it is: not switched off, and not updated.
	if res, warnings := play(t, s); len(warnings) != 0 || res.Java.Updated || !res.Java.Estimated || res.Java.Memory != "3584M" {
		t.Fatalf("%+v %+v", res.Java, warnings)
	}
	shipMods(t, s.pack, 200)
	_, warnings = play(t, s)
	if len(warnings) != 1 || warnings[0].Code != WarnMemoryLow || slices.Contains(s.fake.calls, "setjava") ||
		!strings.Contains(warnings[0].Message, "has 3584M") || !strings.Contains(warnings[0].Message, "packdex java set --local --memory 4608M") {
		t.Fatalf("%+v %v", warnings, s.fake.calls)
	}

	// The command of the warning is what changes it.
	size := "4608M"
	setMemory(t, s, true, &size, nil)
	if res, warnings := play(t, s); len(warnings) != 0 || !res.Java.Updated || res.Java.Estimated || s.fake.java.Settings.Memory != 4608 || isEstimated(t, s) {
		t.Fatalf("%+v %+v", res.Java, warnings)
	}
}

func TestEstimateBesideOtherSettings(t *testing.T) {
	s := memorySetup(t, false)
	create(t, s, "inst")

	// A starting heap above the estimate raises it, or Java would not start.
	low, high := "1G", "5G"
	setMemory(t, s, false, nil, &low)
	if res, _ := play(t, s); s.fake.java.Settings.Memory != 3584 || s.fake.java.Settings.MinMemory != 1024 || !res.Java.Estimated {
		t.Fatalf("%+v", s.fake.java)
	}
	setMemory(t, s, false, nil, &high)
	if _, warnings := play(t, s); len(warnings) != 0 || s.fake.java.Settings.Memory != 5120 || !isEstimated(t, s) {
		t.Fatalf("%+v %+v", s.fake.java, warnings)
	}

	// The pack's own memory replaces it, and is switched off again as usual.
	memory := "8G"
	setMemory(t, s, false, &memory, nil)
	if res, warnings := play(t, s); len(warnings) != 0 || res.Java.Memory != "8G" || res.Java.Estimated || isEstimated(t, s) {
		t.Fatalf("%+v %+v", res.Java, warnings)
	}
}

func TestEstimateChangedInLauncher(t *testing.T) {
	s := memorySetup(t, false)
	create(t, s, "inst")
	s.fake.java = javaIn(sizes(6144, 0))
	res, warnings := play(t, s)
	if len(warnings) != 0 || res.Java.Updated || s.fake.java.Settings.Memory != 6144 || isEstimated(t, s) || !javaRecord(t, s).IsZero() {
		t.Fatalf("%+v %+v", res.Java, warnings)
	}
	s.fake.java = javaIn(sizes(2048, 0))
	_, warnings = play(t, s)
	if len(warnings) != 1 || warnings[0].Code != WarnMemoryLow || !strings.Contains(warnings[0].Message, "Raise it in prism") {
		t.Fatalf("%+v", warnings)
	}
}

func TestCreateWithoutEstimate(t *testing.T) {
	// A pack without mods says nothing about the memory it will need.
	s := newLauncherSetup(t, nil)
	s.fake.createPath = s.game
	if res, warnings := create(t, s, "empty"); len(warnings) != 0 || res.Java.Updated || isEstimated(t, s) {
		t.Fatalf("%+v %+v", res.Java, warnings)
	}
	// Neither does a stale lock.
	s = memorySetup(t, false)
	path := filepath.Join(s.pack, manifest.Filename)
	data, err := os.ReadFile(path) //nolint:gosec // the test pack
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, "[mods]\njei = {}\n"...), 0o600); err != nil { //nolint:gosec // as above
		t.Fatal(err)
	}
	if res, warnings := create(t, s, "stale"); len(warnings) != 0 || res.Java.Updated {
		t.Fatalf("%+v %+v", res.Java, warnings)
	}
}

func TestSmallComputer(t *testing.T) {
	s := memorySetup(t, false)
	s.d.totalMemory = func() int { return 4096 }
	res, warnings := create(t, s, "inst")
	if len(warnings) != 1 || warnings[0].Code != WarnMemoryLow || !strings.Contains(warnings[0].Message, "about 3584M") || res.Java.Memory != "2G" {
		t.Fatalf("%+v %+v", res.Java, warnings)
	}
	// It has what the computer can give, so play has nothing to say.
	if _, warnings := play(t, s); len(warnings) != 0 {
		t.Fatalf("%+v", warnings)
	}
}

func TestPlayMemoryOfLinkedInstance(t *testing.T) {
	for name, c := range map[string]struct {
		managed bool
		global  int
		memory  string
		broken  bool
		want    string
	}{
		"enough":                    {global: 4096},
		"unknown":                   {},
		"linked and low":            {global: 2048, want: "Raise it in prism"},
		"created before, and low":   {managed: true, global: 2048, want: "packdex java set --local --memory 3584M"},
		"set by the pack":           {managed: true, global: 2048, memory: "1G"},
		"the launcher is unwilling": {global: 2048, broken: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := memorySetup(t, c.managed)
			s.fake.global = c.global
			if c.memory != "" {
				setMemory(t, s, false, &c.memory, nil)
			}
			if c.broken {
				s.fake.javaErr = errors.New("broken")
			}
			_, warnings := play(t, s)
			if c.want == "" {
				if len(warnings) != 0 {
					t.Fatalf("%+v", warnings)
				}
				return
			}
			if len(warnings) != 1 || warnings[0].Code != WarnMemoryLow || !strings.Contains(warnings[0].Message, c.want) || slices.Contains(s.fake.calls, "setjava") {
				t.Fatalf("%+v %v", warnings, s.fake.calls)
			}
		})
	}
}

func TestMemory(t *testing.T) {
	s := memorySetup(t, true)
	s.fake.global = 2048
	show := func() (MemoryResult, []model.Warning) {
		t.Helper()
		res, warnings, err := s.d.Memory(context.Background(), MemoryRequest{WorkDir: s.pack})
		if err != nil || slices.Contains(s.fake.calls, "setjava") {
			t.Fatalf("%v %v", err, s.fake.calls)
		}
		return res, warnings
	}
	res, warnings := show()
	if res.Client != (MemorySide{Mods: 100, JarMiB: 1, Estimate: "3584M", Memory: JavaMemory{Value: "3584M", From: JavaEstimate}}) ||
		res.Server.Estimate != "2G" || res.Server.Mods != 0 || *res.Computer != (MemoryComputer{Total: "32G", Limit: "24G"}) ||
		*res.Instance != (MemoryInstance{Launcher: "prism", Instance: "inst", Memory: "2G"}) || len(warnings) != 1 || warnings[0].Code != WarnMemoryLow {
		t.Fatalf("%+v %+v", res, warnings)
	}

	memory := "1G"
	setMemory(t, s, true, &memory, nil)
	if res, warnings = show(); len(warnings) != 0 || res.Client.Memory != (JavaMemory{Value: "1G", From: JavaLocal}) || res.Client.Estimate != "3584M" {
		t.Fatalf("%+v %+v", res, warnings)
	}
	s.fake.javaErr = errors.New("broken")
	s.d.totalMemory = func() int { return 0 }
	if res, warnings = show(); len(warnings) != 1 || warnings[0].Code != WarnJavaNotApplied || res.Instance.Memory != "" || res.Computer != nil {
		t.Fatalf("%+v %+v", res, warnings)
	}
	if _, _, err := s.d.Memory(context.Background(), MemoryRequest{WorkDir: t.TempDir()}); model.CodeOf(err) != model.CodePackNotFound {
		t.Fatal(err)
	}
	if err := os.Symlink("x", filepath.Join(s.pack, "files", "common")); err != nil {
		t.Skip("no symlinks")
	}
	if _, _, err := s.d.Memory(context.Background(), MemoryRequest{WorkDir: s.pack}); model.CodeOf(err) != model.CodeUnsafePath {
		t.Fatal(err)
	}
}

func TestExportMemory(t *testing.T) {
	s := memorySetup(t, false)
	s.d.totalMemory = func() int { return 4096 } // must not matter
	check := func(want int) {
		t.Helper()
		p, err := OpenPack(s.pack)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := s.d.exportMemory(p); err != nil || got != want {
			t.Fatalf("%d %v, want %d", got, err, want)
		}
	}
	check(3584)
	mine, pack := "1G", "8G"
	setMemory(t, s, true, &mine, nil)
	check(3584)
	setMemory(t, s, false, &pack, nil)
	check(8192)
	if _, err := s.d.Export(context.Background(), ExportRequest{WorkDir: s.pack, Target: pkgio.TargetCurseForge}); err != nil {
		t.Fatal(err)
	}
}
