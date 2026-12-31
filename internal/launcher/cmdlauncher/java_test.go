package cmdlauncher

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

func javaSetup(t *testing.T, content string) (*Launcher, launcher.Instance, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(writeInstance(t, dir, "one", content), "instance.toml")
	return New(launcher.Runtime{Options: launcher.Options{Dir: dir}}), launcher.Instance{Name: "one", Path: filepath.Dir(path)}, path
}

func TestJava(t *testing.T) {
	const head = "game_version = '1.21.1'\n\n[config]\n# Extra arguments\n"
	const tail = "custom_jar = ''\n\n# Window\n[config.resolution]\nwidth = 1708\nmin_memory = 7\n"
	fresh := head + "java_args = ''\nmin_memory = 512 # MB\nmax_memory = 4096\n" + tail
	set := head + "java_args = \"-XX:+UseZGC -XX:G1HeapRegionSize=8m\"\nmin_memory = 512 # MB\nmax_memory = 10240\n" + tail
	flags := []string{"-XX:+UseZGC", "-XX:G1HeapRegionSize=8m"}
	noFlags := []string{}
	allDefault := launcher.JavaDefaults{Memory: true, MinMemory: true, Flags: true}
	for name, c := range map[string]struct {
		file     string
		have     model.JavaSettings
		defaults launcher.JavaDefaults
		set      model.JavaSettings
		want     string
	}{
		"new instance": {fresh, model.JavaSettings{Memory: 4096, MinMemory: 512, Flags: noFlags}, allDefault, model.JavaSettings{Memory: 10240, Flags: flags}, set},
		"back to the defaults": {set, model.JavaSettings{Memory: 10240, MinMemory: 512, Flags: flags}, launcher.JavaDefaults{MinMemory: true}, model.JavaSettings{},
			head + "java_args = \"\"\nmin_memory = 512 # MB\nmax_memory = 4096\n" + tail},
		"no change": {fresh, model.JavaSettings{Memory: 4096, MinMemory: 512, Flags: noFlags}, allDefault, model.JavaSettings{}, fresh},
		"0 is not set": {"[config]\nmin_memory = 0\nmax_memory = 0\n", model.JavaSettings{Flags: noFlags}, launcher.JavaDefaults{Flags: true}, model.JavaSettings{Memory: 2048},
			"[config]\nmin_memory = 0\nmax_memory = 2048\n"},
		"no table": {"a = 1\r\n", model.JavaSettings{Flags: noFlags}, launcher.JavaDefaults{Flags: true}, model.JavaSettings{MinMemory: 1024},
			"a = 1\r\n\r\n[config]\r\nmin_memory = 1024\r\n"},
		"no line ends": {"a = 1\n[config]", model.JavaSettings{Flags: noFlags}, launcher.JavaDefaults{Flags: true}, model.JavaSettings{MinMemory: 1024},
			"a = 1\n[config]\nmin_memory = 1024\n"},
		"a small maximum moves the default minimum": {fresh, model.JavaSettings{Memory: 4096, MinMemory: 512, Flags: noFlags}, allDefault, model.JavaSettings{Memory: 256},
			head + "java_args = ''\nmin_memory = 256 # MB\nmax_memory = 256\n" + tail},
	} {
		t.Run(name, func(t *testing.T) {
			l, inst, path := javaSetup(t, c.file)
			got, err := l.Java(context.Background(), inst)
			if err != nil || !got.Settings.Equal(c.have) || got.Default != c.defaults || got.Shared {
				t.Fatalf("%+v %v", got, err)
			}
			if err := l.SetJava(context.Background(), inst, c.set); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path) // #nosec G304 -- a test file
			if err != nil || string(data) != c.want {
				t.Fatalf("%v\n%q\nwant\n%q", err, data, c.want)
			}
		})
	}
}

func TestSetJavaRefusals(t *testing.T) {
	set := model.JavaSettings{Memory: 1024}
	for name, content := range map[string]string{
		"not TOML":       "nope",
		"wrong type":     "[config]\nmax_memory = 'x'\n",
		"inline table":   "config = { max_memory = 4096 }\n",
		"dotted":         "config.max_memory = 4096\n",
		"quoted key":     "[config]\n\"max_memory\" = 4096\n",
		"multiline text": "[config]\nnote = '''\nmax_memory = 5\n'''\nmax_memory = 4096\n",
	} {
		l, inst, path := javaSetup(t, content)
		if err := l.SetJava(context.Background(), inst, set); model.CodeOf(err) != model.CodeStateInvalid {
			t.Errorf("%s: %v", name, err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != content { // #nosec G304 -- a test file
			t.Errorf("%s: changed: %s %v", name, data, err)
		}
	}
	l, inst, path := javaSetup(t, "[config]\n")
	if err := l.SetJava(context.Background(), launcher.Instance{Name: "gone"}, set); model.CodeOf(err) != model.CodeNotFound {
		t.Error(err)
	}
	if _, err := l.Java(context.Background(), launcher.Instance{Name: "a/b"}); model.CodeOf(err) != model.CodeUsage {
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

func TestJavaMaximum(t *testing.T) {
	for file, want := range map[string]int{"a = 1\n": 0, "[config]\nmax_memory = 8192\n": 8192} {
		l, inst, _ := javaSetup(t, file)
		if got, err := l.Java(context.Background(), inst); err != nil || got.Maximum != want {
			t.Errorf("%s: %+v %v", file, got, err)
		}
	}
}
