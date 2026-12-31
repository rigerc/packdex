package prism

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

func javaSetup(t *testing.T, cfg string, procs launcher.ProcessLister) (*Prism, launcher.Instance, string) {
	t.Helper()
	data := t.TempDir()
	dir := instanceDir(t, data, "one", "", "minecraft")
	path := filepath.Join(dir, "instance.cfg")
	write(t, path, cfg)
	return newTestPrism(data, procs), launcher.Instance{Name: "one", Path: filepath.Join(dir, "minecraft")}, path
}

func TestJava(t *testing.T) {
	zgc := []string{"-XX:+UseZGC", "-XX:+ZGenerational"}
	none := model.JavaSettings{}
	full := "[General]\nConfigVersion=1.3\n; note\nJvmArgs=\"-XX:+UseZGC -XX:+ZGenerational\"\nMaxMemAlloc=10240\nMinMemAlloc=512\nOverrideJavaArgs=true\nOverrideMemory=true\nname=x\n\n[UI]\nJvmArgs=other\n"
	for name, c := range map[string]struct {
		file      string
		have, set model.JavaSettings
		want      string
	}{
		"no change": {full, model.JavaSettings{Memory: 10240, MinMemory: 512, Flags: zgc}, model.JavaSettings{Memory: 10240, MinMemory: 512, Flags: zgc}, full},
		"what Create writes": {"InstanceType=OneSix\nname=x\n", none, model.JavaSettings{Memory: 10240, Flags: zgc},
			"InstanceType=OneSix\nname=x\nOverrideMemory=true\nMinMemAlloc=512\nMaxMemAlloc=10240\nOverrideJavaArgs=true\nJvmArgs=-XX:+UseZGC -XX:+ZGenerational\n"},
		"a section": {"[General]\nConfigVersion=1.3\nname=x\n\n[UI]\na=b\n", none, model.JavaSettings{Memory: 256, Flags: []string{"-XX:+UseZGC"}},
			"[General]\nConfigVersion=1.3\nname=x\nOverrideMemory=true\nMinMemAlloc=256\nMaxMemAlloc=256\nOverrideJavaArgs=true\nJvmArgs=-XX:+UseZGC\n\n[UI]\na=b\n"},
		"flags with a value are quoted": {"[General]\nConfigVersion=1.3\n", none, model.JavaSettings{Flags: []string{"-XX:G1HeapRegionSize=8m"}},
			"[General]\nConfigVersion=1.3\nOverrideJavaArgs=true\nJvmArgs=\"-XX:G1HeapRegionSize=8m\"\n"},
		"disabled is not set": {"[General]\nConfigVersion=1.3\nOverrideMemory=false\nMinMemAlloc=1\nMaxMemAlloc=2\nJvmArgs=-Da\n", none, model.JavaSettings{MinMemory: 1024},
			"[General]\nConfigVersion=1.3\nOverrideMemory=true\nMinMemAlloc=1024\nJvmArgs=-Da\n"},
		"off": {full, model.JavaSettings{Memory: 10240, MinMemory: 512, Flags: zgc}, none,
			"[General]\nConfigVersion=1.3\n; note\nOverrideJavaArgs=false\nOverrideMemory=false\nname=x\n\n[UI]\nJvmArgs=other\n"},
		"no flags": {full, model.JavaSettings{Memory: 10240, MinMemory: 512, Flags: zgc}, model.JavaSettings{Memory: 10240, MinMemory: 512, Flags: []string{}},
			"[General]\nConfigVersion=1.3\n; note\nJvmArgs=\nMaxMemAlloc=10240\nMinMemAlloc=512\nOverrideJavaArgs=true\nOverrideMemory=true\nname=x\n\n[UI]\nJvmArgs=other\n"},
		"CRLF without a last line end": {"[general]\r\nname=x", none, model.JavaSettings{Flags: []string{}},
			"[general]\r\nname=x\r\nOverrideJavaArgs=true\r\nJvmArgs=\r\n"},
		"only another section": {"[UI]\nOverrideMemory=true\n", none, model.JavaSettings{Flags: []string{}},
			"OverrideJavaArgs=true\nJvmArgs=\n[UI]\nOverrideMemory=true\n"},
		"empty": {"", none, model.JavaSettings{Flags: []string{}}, "OverrideJavaArgs=true\nJvmArgs=\n"},
		// Prism's old parser would hand the quotes to Java, so these are not two flags.
		"old quotes":   {"OverrideJavaArgs=1\nJvmArgs=\"-XX:+A -XX:+B\"\n", model.JavaSettings{Flags: []string{`"-XX:+A`, `-XX:+B"`}}, none, "OverrideJavaArgs=false\n"},
		"odd numbers":  {"OverrideMemory=true\nMaxMemAlloc=x\nMinMemAlloc=-1\n", none, none, "OverrideMemory=true\nMaxMemAlloc=x\nMinMemAlloc=-1\n"},
		"repeated key": {"OverrideMemory=true\nMaxMemAlloc=1\nMaxMemAlloc=2048\n", model.JavaSettings{Memory: 2048}, none, "OverrideMemory=false\n"},
	} {
		t.Run(name, func(t *testing.T) {
			p, inst, path := javaSetup(t, c.file, nil)
			got, err := p.Java(context.Background(), inst)
			if err != nil || !got.Settings.Equal(c.have) {
				t.Fatalf("%+v %v", got, err)
			}
			if err := p.SetJava(context.Background(), inst, c.set); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path) // #nosec G304 -- a test file
			if err != nil || string(data) != c.want {
				t.Fatalf("%v\n%s\nwant\n%s", err, data, c.want)
			}
			again, err := p.Java(context.Background(), inst)
			if err != nil || again.Settings.Memory != c.set.Memory || !again.Settings.Equal(model.JavaSettings{
				Memory: c.set.Memory, MinMemory: again.Settings.MinMemory, Flags: c.set.Flags,
			}) {
				t.Fatalf("%+v %v", again, err)
			}
		})
	}
}

func TestSetJavaRefusals(t *testing.T) {
	set := model.JavaSettings{Memory: 1024}
	const cfg = "name=x\n"
	open := func() ([]launcher.Process, error) { return []launcher.Process{{Name: "prismlauncher"}}, nil }
	p, inst, path := javaSetup(t, cfg, open)
	if err := p.SetJava(context.Background(), inst, set); model.CodeOf(err) != model.CodeConflict {
		t.Fatal(err)
	}
	if err := p.SetJava(context.Background(), inst, model.JavaSettings{}); err != nil {
		t.Fatalf("nothing to change needs no closed launcher: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != cfg { // #nosec G304 -- a test file
		t.Fatalf("%s %v", data, err)
	}

	p, inst, path = javaSetup(t, cfg, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Java(ctx, inst); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	for name, code := range map[string]model.Code{"a/b": model.CodeUsage, "gone": model.CodeNotFound} {
		if err := p.SetJava(context.Background(), launcher.Instance{Name: name}, set); model.CodeOf(err) != code {
			t.Errorf("%s: %v", name, err)
		}
	}
	other := path + ".real"
	if err := os.Rename(path, other); err != nil {
		t.Fatal(err)
	}
	if got, err := p.Java(context.Background(), inst); err != nil || !got.Settings.IsZero() {
		t.Errorf("%+v %v", got, err)
	}
	if err := p.SetJava(context.Background(), inst, set); model.CodeOf(err) != model.CodeNotFound {
		t.Error(err)
	}
	if err := os.Symlink(other, path); err != nil {
		t.Skip(err)
	}
	if _, err := p.Java(context.Background(), inst); model.CodeOf(err) != model.CodeUnsafePath {
		t.Error(err)
	}
	if err := p.SetJava(context.Background(), inst, set); model.CodeOf(err) != model.CodeUnsafePath {
		t.Error(err)
	}
}

func TestJavaMaximum(t *testing.T) {
	const global = "[General]\nMaxMemAlloc=10240\n[UI]\nMaxMemAlloc=1\n"
	for name, c := range map[string]struct {
		instance, global string
		want             int
	}{
		"its own":             {"OverrideMemory=true\nMaxMemAlloc=6144\n", global, 6144},
		"switched off":        {"OverrideMemory=false\nMaxMemAlloc=6144\n", global, 10240},
		"only a minimum":      {"OverrideMemory=true\nMinMemAlloc=512\n", global, 10240},
		"nobody chose one":    {"name=x\n", "[General]\nname=x\n", 0},
		"no Prism settings":   {"name=x\n", "", 0},
		"no instance.cfg yet": {"", global, 10240},
	} {
		p, inst, path := javaSetup(t, c.instance, nil)
		if c.instance == "" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}
		if c.global != "" {
			write(t, filepath.Join(p.rt.Options.Dir, "prismlauncher.cfg"), c.global)
		}
		if got, err := p.Java(context.Background(), inst); err != nil || got.Maximum != c.want {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}
