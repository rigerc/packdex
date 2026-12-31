package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/model"
)

func javaPack(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), []byte(header+body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readIn(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name)) // #nosec G304 -- a test file
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestJavaSetInPack(t *testing.T) {
	d := &Deps{} // no network, no keyring
	dir := javaPack(t, "")
	memory, low := "10g", "512M"
	res, warnings, err := d.JavaSet(JavaSetRequest{Dir: dir, Side: model.SideClient, Memory: &memory, MinMemory: &low, Flags: []string{"-XX:+UseZGC"}, SetFlags: true})
	if err != nil || len(warnings) != 0 || !res.Changed || res.Format != 3 || res.File != "packdex.toml" || res.Effective.Memory != (JavaMemory{"10G", JavaPack}) {
		t.Fatalf("%+v %v %v", res, warnings, err)
	}
	want := strings.Replace(header, "format = 1", "format = 3", 1) + "\n[java.client]\nmemory = \"10G\"\nmin_memory = \"512M\"\nflags = [\"-XX:+UseZGC\"]\n"
	if got := readIn(t, dir, "packdex.toml"); got != want {
		t.Fatalf("got:\n%s", got)
	}
	// Changing a setting must not make up a lock.
	if _, err := os.Stat(filepath.Join(dir, "packdex.lock")); !os.IsNotExist(err) {
		t.Fatalf("a lock was written: %v", err)
	}

	// Only the named field changes, and "" removes one.
	empty := ""
	res, _, err = d.JavaSet(JavaSetRequest{Dir: dir, Side: model.SideClient, MinMemory: &empty})
	if err != nil || !res.Changed || res.Format != 0 || res.Effective.MinMemory.From != JavaUnset || res.Effective.Memory.Value != "10G" || len(res.Effective.Flags.Value) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if res, _, err = d.JavaSet(JavaSetRequest{Dir: dir, Side: model.SideClient, Memory: &memory}); err != nil || res.Changed {
		t.Fatalf("same again: %+v %v", res, err)
	}
	res, _, err = d.JavaSet(JavaSetRequest{Dir: dir, Side: model.SideClient, Flags: nil, SetFlags: true})
	if err != nil || res.Effective.Flags.From != JavaUnset {
		t.Fatalf("flags removed: %+v %v", res, err)
	}
	if res, _, err = d.JavaUnset(dir, model.SideClient, false); err != nil || !res.Changed || res.Effective.Memory.From != JavaUnset {
		t.Fatalf("%+v %v", res, err)
	}
	if got := readIn(t, dir, "packdex.toml"); strings.Contains(got, "java") || !strings.Contains(got, "format = 3") || !strings.Contains(got, "# the mods") {
		t.Fatalf("got:\n%s", got)
	}
	if res, _, err = d.JavaUnset(dir, model.SideClient, false); err != nil || res.Changed {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestJavaLocalWins(t *testing.T) {
	d := &Deps{}
	dir := javaPack(t, "\n[java.client]\nmemory = \"10G\"\nmin_memory = \"4G\"\nflags = [\"-XX:+UseZGC\"]\n[java.server]\nmemory = \"8G\"\n")
	replaceFormat(t, dir)
	before := readIn(t, dir, "packdex.toml")
	game := t.TempDir()
	if err := install.WriteLocal(dir, install.Local{Format: 1, Client: game, Launcher: &install.Launcher{Name: "prism", Instance: "x", Managed: true}}); err != nil {
		t.Fatal(err)
	}
	memory := "6G"
	res, _, err := d.JavaSet(JavaSetRequest{Dir: dir, Side: model.SideClient, Local: true, Memory: &memory, Flags: []string{}, SetFlags: true})
	if err != nil || !res.Changed || res.File != ".packdex/local.toml" || res.Effective.Memory != (JavaMemory{"6G", JavaLocal}) ||
		res.Effective.MinMemory != (JavaMemory{"4G", JavaPack}) || res.Effective.Flags.From != JavaLocal || len(res.Effective.Flags.Value) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if readIn(t, dir, "packdex.toml") != before {
		t.Error("--local changed packdex.toml")
	}
	local, err := install.ReadLocal(dir)
	if err != nil || local.Client != game || local.Launcher == nil || !local.Launcher.Managed {
		t.Fatalf("local.toml lost something: %+v %v", local, err)
	}
	// From a folder below, as every command.
	below := filepath.Join(dir, "files")
	if err := os.Mkdir(below, 0o750); err != nil {
		t.Fatal(err)
	}
	got, err := d.EffectiveJava(below, model.SideClient)
	if err != nil || !got.Equal(model.JavaSettings{Memory: 6144, MinMemory: 4096, Flags: []string{}}) {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := d.EffectiveJava(dir, model.SideServer); err != nil || !got.Equal(model.JavaSettings{Memory: 8192, MinMemory: 0, Flags: nil}) {
		t.Fatalf("%+v %v", got, err)
	}
	all, warnings, err := d.Java(dir)
	if err != nil || len(warnings) != 0 || all.Client.Memory.From != JavaLocal || all.Server.Memory.From != JavaPack || all.Server.Flags.From != JavaUnset {
		t.Fatalf("%+v %v %v", all, warnings, err)
	}

	// 2G does not fit the pack's min_memory of 4G.
	memory = "2G"
	_, _, err = d.JavaSet(JavaSetRequest{Dir: dir, Side: model.SideClient, Local: true, Memory: &memory})
	wantCode(t, err, model.CodeUsage)
	wantHint(t, err, "packdex java")
	// The pack's own change goes through with a warning: local.toml is this
	// computer's business.
	high := "9G"
	_, warnings, err = d.JavaSet(JavaSetRequest{Dir: dir, Side: model.SideClient, MinMemory: &high})
	if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0].Message, "do not fit together") {
		t.Fatalf("%v %v", warnings, err)
	}
	_, err = d.EffectiveJava(dir, model.SideClient)
	wantCode(t, err, model.CodeManifestInvalid)
	if all, warnings, err = d.Java(dir); err != nil || len(warnings) != 1 || all.Client.MinMemory.Value != "9G" {
		t.Fatalf("%+v %v %v", all, warnings, err)
	}
	if res, _, err = d.JavaUnset(dir, model.SideClient, true); err != nil || !res.Changed || res.Effective.Flags.From != JavaPack {
		t.Fatalf("%+v %v", res, err)
	}
	if res, _, err = d.JavaUnset(dir, model.SideClient, true); err != nil || res.Changed {
		t.Fatalf("%+v %v", res, err)
	}
}

func replaceFormat(t *testing.T, dir string) {
	t.Helper()
	src := strings.Replace(readIn(t, dir, "packdex.toml"), "format = 1", "format = 3", 1)
	if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestJavaErrors(t *testing.T) {
	d := &Deps{}
	dir := javaPack(t, "")
	before := readIn(t, dir, "packdex.toml")
	bad, one, two := "lots", "1G", "2G"
	for name, q := range map[string]JavaSetRequest{
		"nothing":       {},
		"bad size":      {Memory: &bad},
		"min above max": {Memory: &one, MinMemory: &two},
		"agent":         {Flags: []string{"-javaagent:x"}, SetFlags: true},
	} {
		for _, local := range []bool{false, true} {
			q.Dir, q.Side, q.Local = dir, model.SideServer, local
			if _, _, err := d.JavaSet(q); model.CodeOf(err) != model.CodeUsage {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	if readIn(t, dir, "packdex.toml") != before {
		t.Error("a refused change was written")
	}
	if _, err := os.Stat(filepath.Join(dir, ".packdex")); !os.IsNotExist(err) {
		t.Errorf("local.toml was written: %v", err)
	}

	none := t.TempDir()
	_, _, err := d.Java(none)
	wantCode(t, err, model.CodePackNotFound)
	_, _, err = d.JavaUnset(none, model.SideClient, false)
	wantCode(t, err, model.CodePackNotFound)
	_, err = d.EffectiveJava(none, model.SideClient)
	wantCode(t, err, model.CodePackNotFound)

	inline := javaPack(t, "")
	src := "java = { server = {} }\n" + strings.Replace(header, "format = 1", "format = 3", 1)
	if err := os.WriteFile(filepath.Join(inline, "packdex.toml"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err = d.JavaSet(JavaSetRequest{Dir: inline, Side: model.SideClient, Memory: &one})
	wantCode(t, err, model.CodeManifestInvalid)
	wantHint(t, err, "by hand")
	if err := os.MkdirAll(filepath.Join(dir, ".packdex"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".packdex", "local.toml"), []byte("format = 1\n[java.client]\nflags = [\"-cp\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err = d.Java(dir)
	wantCode(t, err, model.CodeManifestInvalid)
}

func TestJavaLeavesTheLockAlone(t *testing.T) {
	w := newWorld(t, header)
	p, err := OpenPack(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	before := readIn(t, w.dir, "packdex.lock")
	memory := "4G"
	if _, _, err := w.d.JavaSet(JavaSetRequest{Dir: w.dir, Side: model.SideClient, Memory: &memory}); err != nil {
		t.Fatal(err)
	}
	if p, err = OpenPack(w.dir); err != nil {
		t.Fatal(err)
	}
	if err := p.CheckLock(); err != nil {
		t.Errorf("the lock is stale: %v", err)
	}
	if readIn(t, w.dir, "packdex.lock") != before {
		t.Error("the lock was rewritten")
	}
}

func TestLocalJavaSurvivesOtherCommands(t *testing.T) {
	s := newLauncherSetup(t, nil)
	want := model.JavaSettings{Memory: 6144, MinMemory: 0, Flags: []string{}}
	var l install.Local
	if err := install.WriteLocal(s.pack, l.SetJava(model.SideClient, want)); err != nil {
		t.Fatal(err)
	}
	check := func(what string) {
		t.Helper()
		got, err := install.ReadLocal(s.pack)
		if err != nil || !got.GetJava(model.SideClient).Equal(want) {
			t.Fatalf("after %s: %+v %v", what, got, err)
		}
	}
	if _, _, err := s.d.LauncherLink(context.Background(), LauncherLinkRequest{WorkDir: s.pack, Launcher: "prism", Instance: "inst"}); err != nil {
		t.Fatal(err)
	}
	check("link")
	s.fake.createPath = s.game
	if _, _, err := s.d.LauncherCreate(context.Background(), LauncherCreateRequest{WorkDir: s.pack, Launcher: "prism", Instance: "new"}); err != nil {
		t.Fatal(err)
	}
	check("create")
	if _, _, err := s.d.Install(context.Background(), InstallRequest{WorkDir: s.pack, Side: model.SideClient, To: filepath.Join(t.TempDir(), "g")}); err != nil {
		t.Fatal(err)
	}
	check("install --to")
}
