package pandora

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

func javaSetup(t *testing.T, content string, procs ...launcher.Process) (*Launcher, launcher.Instance, string) {
	t.Helper()
	dir := t.TempDir()
	inst := filepath.Join(dir, "instances", "one")
	if err := os.MkdirAll(inst, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(inst, "info_v1.json")
	if err := os.WriteFile(path, []byte(content), 0o640); err != nil { // #nosec G306 -- the mode is under test
		t.Fatal(err)
	}
	l := newWith(launcher.Runtime{Options: launcher.Options{Dir: dir}}, func() ([]launcher.Process, error) { return procs, nil })
	l.settle = time.Millisecond
	return l, launcher.Instance{Name: "one", Path: filepath.Join(inst, ".minecraft")}, path
}

func TestJava(t *testing.T) {
	const kept = `"minecraft_version":"1.21.1","loader":"NeoForge","zzz":{"a":[1.50,null]}`
	full := `{` + kept + `,"memory":{"enabled":true,"min":512,"max":10240,"x":1},"jvm_flags":{"enabled":true,"flags":"-XX:ReservedCodeCacheSize=512m -XX:+UseZGC"}}`
	flags := []string{"-XX:ReservedCodeCacheSize=512m", "-XX:+UseZGC"}
	none := model.JavaSettings{}
	for name, c := range map[string]struct {
		file string
		have model.JavaSettings
		set  model.JavaSettings
		want string // memory and jvm_flags afterwards; "" is the same file
	}{
		"no change": {full, model.JavaSettings{Memory: 10240, MinMemory: 512, Flags: flags}, model.JavaSettings{Memory: 10240, MinMemory: 512, Flags: flags}, ""},
		"fresh": {`{` + kept + `}`, none, model.JavaSettings{Memory: 8192, Flags: flags[1:]},
			`"memory":{"enabled":true,"min":512,"max":8192},"jvm_flags":{"enabled":true,"flags":"-XX:+UseZGC"}`},
		"only the minimum": {`{` + kept + `}`, none, model.JavaSettings{MinMemory: 6144}, `"memory":{"enabled":true,"min":6144,"max":6144}`},
		"only the flags": {full, model.JavaSettings{Memory: 10240, MinMemory: 512, Flags: flags}, model.JavaSettings{Memory: 10240, MinMemory: 512, Flags: []string{}},
			`"memory":{"enabled":true,"min":512,"max":10240,"x":1},"jvm_flags":{"enabled":true,"flags":""}`},
		"off": {full, model.JavaSettings{Memory: 10240, MinMemory: 512, Flags: flags}, none,
			`"memory":{"enabled":false,"min":512,"max":4096,"x":1},"jvm_flags":{"enabled":false,"flags":""}`},
		"disabled is not set": {`{` + kept + `,"memory":{"enabled":false,"min":1,"max":2},"jvm_flags":{"enabled":false,"flags":"-Da=b"}}`, none, model.JavaSettings{Memory: 256},
			`"memory":{"enabled":true,"min":256,"max":256},"jvm_flags":{"enabled":false,"flags":"-Da=b"}`},
		"odd shapes are not set": {`{` + kept + `,"memory":7,"jvm_flags":null}`, none, model.JavaSettings{Memory: 8192, Flags: []string{}},
			`"memory":{"enabled":true,"min":512,"max":8192},"jvm_flags":{"enabled":true,"flags":""}`},
	} {
		t.Run(name, func(t *testing.T) {
			l, inst, path := javaSetup(t, c.file)
			got, err := l.Java(context.Background(), inst)
			if err != nil || !got.Settings.Equal(c.have) || got.Shared != (c.have.Memory != 0) {
				t.Fatalf("%+v %v", got, err)
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			os.SameFile(before, before) // Windows looks the identity up only now
			if err := l.SetJava(context.Background(), inst, c.set); err != nil {
				t.Fatal(err)
			}
			after, err := os.Stat(path)
			if err != nil || after.Mode() != before.Mode() || os.SameFile(before, after) != (c.want == "") {
				t.Fatalf("%v %v", after, err)
			}
			want := c.file
			if c.want != "" {
				want = `{` + kept + `,` + c.want + `}`
			}
			data, err := os.ReadFile(path) // #nosec G304 -- a test file
			if err != nil {
				t.Fatal(err)
			}
			var a, b any
			if err := errors.Join(json.Unmarshal(data, &a), json.Unmarshal([]byte(want), &b)); err != nil || !reflect.DeepEqual(a, b) {
				t.Fatalf("%v\n%s\n%s", err, data, want)
			}
		})
	}
}

func TestJavaErrors(t *testing.T) {
	set := model.JavaSettings{Memory: 1024}
	for content, code := range map[string]model.Code{"nope": model.CodeStateInvalid, "null": model.CodeStateInvalid} {
		l, inst, _ := javaSetup(t, content)
		if _, err := l.Java(context.Background(), inst); model.CodeOf(err) != code {
			t.Errorf("%s: %v", content, err)
		}
		if err := l.SetJava(context.Background(), inst, set); model.CodeOf(err) != code {
			t.Errorf("%s: %v", content, err)
		}
	}
	l, inst, path := javaSetup(t, "{}")
	if err := l.SetJava(context.Background(), launcher.Instance{Name: "../x"}, set); model.CodeOf(err) != model.CodeUsage {
		t.Error(err)
	}
	if err := l.SetJava(context.Background(), launcher.Instance{Name: "gone"}, set); model.CodeOf(err) != model.CodeNotFound {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := l.SetJava(ctx, inst, set); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	other := path + ".real"
	if err := errors.Join(os.Rename(path, other), os.Symlink(other, path)); err != nil {
		t.Skip(err)
	}
	if err := l.SetJava(context.Background(), inst, set); model.CodeOf(err) != model.CodeUnsafePath {
		t.Error(err)
	}
}

// An open Pandora reads the file again, but only after a moment.
func TestSetJavaWaitsForPandora(t *testing.T) {
	l, inst, _ := javaSetup(t, "{}", launcher.Process{Name: "pandora_launcher"})
	l.settle = 50 * time.Millisecond
	start := time.Now()
	if err := l.SetJava(context.Background(), inst, model.JavaSettings{Memory: 1024}); err != nil || time.Since(start) < l.settle {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	// Being cancelled then is no failure: the file is written.
	l.settle = time.Hour
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := l.SetJava(ctx, inst, model.JavaSettings{Memory: 2048}); err != nil {
		t.Fatal(err)
	}
	if got, err := l.Java(context.Background(), inst); err != nil || got.Settings.Memory != 2048 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestJavaMaximum(t *testing.T) {
	for file, want := range map[string]int{
		`{}`: 4096, `{"memory":{"enabled":false,"min":512,"max":8192}}`: 4096, `{"memory":{"enabled":true,"min":512,"max":8192}}`: 8192,
	} {
		l, inst, _ := javaSetup(t, file)
		if got, err := l.Java(context.Background(), inst); err != nil || got.Maximum != want {
			t.Errorf("%s: %+v %v", file, got, err)
		}
	}
}
