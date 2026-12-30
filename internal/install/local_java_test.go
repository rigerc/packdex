package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestLocalJavaRoundTrip(t *testing.T) {
	dir := t.TempDir()
	client := model.JavaSettings{Memory: 6144, MinMemory: 512, Flags: []string{}}
	server := model.JavaSettings{Memory: 0, MinMemory: 0, Flags: []string{"-XX:+UseZGC"}}
	var l Local
	if !l.GetJava(model.SideClient).IsZero() || l.SetJava(model.SideClient, model.JavaSettings{}) != (Local{}) {
		t.Fatal("settings out of nothing")
	}
	with := l.SetJava(model.SideClient, client).SetJava(model.SideServer, server)
	if l.Java != nil {
		t.Fatal("SetJava changed its receiver")
	}
	if err := WriteLocal(dir, with); err != nil {
		t.Fatal(err)
	}
	// What install --to and launcher link do: read, change one thing, write.
	got, err := ReadLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	got = got.Set(model.SideClient, filepath.Join(dir, "game"))
	got.Launcher = &Launcher{Name: "prism", Instance: "x", Managed: false}
	if err := WriteLocal(dir, got); err != nil {
		t.Fatal(err)
	}
	got, err = ReadLocal(dir)
	if err != nil || got.Format != 1 || got.Launcher == nil || got.Client == "" ||
		!got.GetJava(model.SideClient).Equal(client) || !got.GetJava(model.SideServer).Equal(server) {
		t.Fatalf("%+v %v", got, err)
	}
	// The empty list is still there, and an unset one is not written.
	data, err := os.ReadFile(filepath.Join(dir, ".packdex", "local.toml")) // #nosec G304 -- a test file
	if err != nil || strings.Count(string(data), "flags = ") != 2 || !strings.Contains(string(data), "flags = []") {
		t.Fatalf("%v\n%s", err, data)
	}
	if err := WriteLocal(dir, got.SetJava(model.SideClient, model.JavaSettings{}).SetJava(model.SideServer, model.JavaSettings{})); err != nil {
		t.Fatal(err)
	}
	if got, err = ReadLocal(dir); err != nil || got.Java != nil || got.Launcher == nil {
		t.Fatalf("%+v %v", got, err)
	}
	bad := l.SetJava(model.SideServer, model.JavaSettings{Memory: 0, MinMemory: 0, Flags: []string{"-javaagent:x"}})
	wantCode(t, WriteLocal(dir, bad), model.CodeManifestInvalid)
}

func TestLocalJavaValidation(t *testing.T) {
	dir := t.TempDir()
	schema := compileLocalSchema(t)
	for _, tt := range []struct {
		body   string
		schema bool   // whether the schema, which knows only shapes, accepts it
		want   string // part of the error; "" is valid
	}{
		{"[java]\n", true, ""},
		{"[java.client]\n", true, ""},
		{"[java.client]\nmemory = \"10g\"\nmin_memory = \"512M\"\nflags = [\"-XX:+UseZGC\"]\n[java.server]\nflags = []\n", true, ""},
		{"[java.client]\nmemory = \"1G\"\nmin_memory = \"2G\"\n", true, "java.client.min_memory"},
		{"[java.client]\nflags = [\"-XX:MaxHeapSize=1g\"]\n", true, "java.client.flags"},
		{"[java.server]\nflags = [\"-XX:VMOptionsFile=1\"]\n", true, "java.server.flags"},
		{"[java.client]\nflags = [\"-javaagent:x.jar\"]\n", false, "java.client.flags"},
		{"[java.client]\nflags = [\"\"]\n", false, "java.client.flags"},
		{"[java.client]\nmemory = \"0G\"\n", false, "java.client.memory"},
		{"[java.client]\nmemory = 10\n", false, "wrong fields"},
		{"[java.client]\nflags = \"-XX:+A\"\n", false, "wrong fields"},
		{"[java.client]\npath = \"/bin/java\"\n", false, "wrong fields"},
		{"[launcher]\nname = \"prism\"\ninstance = \"x\"\n[launcher.java]\nmemory = \"1G\"\nmin_memory = \"2G\"\nflags = []\n", true, ""},
		{"[launcher]\nname = \"prism\"\ninstance = \"x\"\n[launcher.java]\nmin_memory = \"2\"\n", false, "launcher.java.min_memory"},
		{"[launcher]\nname = \"prism\"\ninstance = \"x\"\n[launcher.java]\nflags = [\"-Dx=y\"]\n", false, "launcher.java.flags"},
		{"[launcher]\nname = \"prism\"\ninstance = \"x\"\n[launcher.java]\npath = \"x\"\n", false, "wrong fields"},
		{"[java.both]\nmemory = \"1G\"\n", false, "wrong fields"},
	} {
		doc := "format = 1\n" + tt.body
		if got := localSchemaAccepts(t, schema, doc); got != tt.schema {
			t.Errorf("schema accepts = %v:\n%s", got, doc)
		}
		put(t, dir, map[string]string{".packdex/local.toml": doc})
		_, err := ReadLocal(dir)
		if tt.want == "" {
			if err != nil {
				t.Errorf("%v\n%s", err, doc)
			}
			continue
		}
		var e *model.Error
		if !errors.As(err, &e) || e.Code != model.CodeManifestInvalid || !strings.Contains(e.Message, tt.want) || e.Hint == "" {
			t.Errorf("%v\n%s", err, doc)
		}
	}
}

func TestLauncherJavaRecord(t *testing.T) {
	dir := t.TempDir()
	plain := Launcher{Name: "prism", Instance: "x", Managed: true, Java: nil}
	// The fields can be from different times, so they need not fit together.
	want := model.JavaSettings{Memory: 1024, MinMemory: 2048, Flags: []string{}}
	with := plain.WithJava(want)
	if plain.Java != nil || !plain.GetJava().IsZero() || with.WithJava(model.JavaSettings{}).Java != nil {
		t.Fatal("the record is wrong")
	}
	if err := WriteLocal(dir, Local{Format: 1, Launcher: &with}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadLocal(dir)
	if err != nil || !got.Launcher.GetJava().Equal(want) || !got.Launcher.Managed {
		t.Fatalf("%+v %v", got.Launcher, err)
	}
	bad := plain.WithJava(model.JavaSettings{Memory: 0, MinMemory: 0, Flags: []string{"-javaagent:x"}})
	wantCode(t, WriteLocal(dir, Local{Format: 1, Launcher: &bad}), model.CodeManifestInvalid)
	if !bad.GetJava().IsZero() {
		t.Fatal("read an invalid record")
	}
}
