package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSearchPickerAdd: add without a reference asks what to look for and which
// hits to add, and names the projects by their mr: or cf: reference.
func TestSearchPickerAdd(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stdin  string
		exit   int
		stdout string
	}{
		"picked":   {"twin\n1\n", 0, "added    twin 1.0 from modrinth"},
		"no query": {"\n", 1, ""},
		"no pick":  {"twin\n\n", 1, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := servedPack(t, twin(t))
			p.env.Interactive, p.env.StdinTerminal, p.env.Stdin = true, true, strings.NewReader(c.stdin)
			code, stdout, stderr := p.run("add")
			if code != c.exit || !strings.Contains(stdout, c.stdout) {
				t.Fatalf("exit %d, want %d\nstdout: %sstderr: %s", code, c.exit, stdout, stderr)
			}
			if name == "picked" && !strings.Contains(stderr, "What are you looking for?") {
				t.Fatalf("no prompt: %s", stderr)
			}
		})
	}
}

// TestRmPicker: rm without keys asks which entries to remove, and no answer
// removes nothing.
func TestRmPicker(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stdin    string
		exit     int
		want     string
		firstAdd bool
	}{
		"confirmed":  {"1\ny\n", 0, "removed", true},
		"declined":   {"1\nn\n", 0, "Nothing was removed", true},
		"empty pack": {"", 4, "the pack has no entries", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := servedPack(t, twin(t))
			p.env.Interactive, p.env.StdinTerminal, p.env.Stdin = true, true, strings.NewReader(c.stdin)
			if c.firstAdd {
				if code, _, stderr := p.run("add", "mr:twin"); code != 0 {
					t.Fatalf("add: exit %d: %s", code, stderr)
				}
			}
			code, stdout, stderr := p.run("rm")
			if code != c.exit || !strings.Contains(stdout+stderr, c.want) {
				t.Fatalf("exit %d, want %d\nstdout: %sstderr: %s", code, c.exit, stdout, stderr)
			}
		})
	}
}

// TestExportPicker: export without a target asks which one to build.
func TestExportPicker(t *testing.T) {
	t.Parallel()
	p := servedPack(t, twin(t))
	p.env.Interactive, p.env.StdinTerminal, p.env.Stdin = true, true, strings.NewReader("1\n")
	if code, _, stderr := p.run("add", "mr:twin"); code != 0 {
		t.Fatalf("add: exit %d: %s", code, stderr)
	}
	code, stdout, stderr := p.run("export")
	if code != 0 || !strings.Contains(stdout, "Wrote") {
		t.Fatalf("exit %d: %s%s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "Export target:") {
		t.Fatalf("no prompt: %s", stderr)
	}
}

// TestPickOneArgument: the commands that need an argument ask for it, and an
// answer gives the same result as the argument.
func TestPickOneArgument(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, stdin string
		args        []string
		exit        int
		want        string // in stdout or stderr
	}{
		{"pin", "1\n", []string{"pin"}, 0, "twin is pinned to 1.0"},
		{"pin remove without pins", "", []string{"pin", "--remove"}, 4, "no entry is pinned"},
		{"why", "2\n", []string{"why"}, 0, "twin: requested"},
		{"why bad answer", "9\n", []string{"why"}, 4, "not one of the choices"},
		{"search", "twin\n", []string{"search"}, 0, "[moddex]"},
		{"search nothing", "\n", []string{"search"}, 1, "cancelled"},
		{"info", "twin\n1\n", []string{"info"}, 0, "license: MIT"},
		{"import nothing", "\n", []string{"import"}, 1, "cancelled"},
		{"import missing", "nope.mrpack\n", []string{"import"}, -1, "nope.mrpack"},
		{"config get", "1\n", []string{"config", "get"}, 0, "auto"},
		{"config set", "1\ndirect\n", []string{"config", "set"}, 0, "catalog = direct"},
		{"config set value", "7\n", []string{"config", "set", "concurrency"}, 0, "concurrency = 7"},
		{"config set no value", "\n", []string{"config", "set", "launchers.prism.dir"}, 2, "needs a value"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := servedPack(t, twin(t))
			for _, ref := range []string{"mr:twin", "mine.jar"} {
				if code, _, stderr := p.run("add", ref); code != 0 {
					t.Fatalf("add %s: exit %d: %s", ref, code, stderr)
				}
			}
			p.env.Interactive, p.env.StdinTerminal, p.env.Stdin = true, true, strings.NewReader(c.stdin)
			code, stdout, stderr := p.run(c.args...)
			if code != c.exit && (c.exit != -1 || code == 0) || !strings.Contains(stdout+stderr, c.want) {
				t.Fatalf("exit %d, want %d\nstdout: %sstderr: %s", code, c.exit, stdout, stderr)
			}
		})
	}
}

// TestPinPickerOffersWhatPinTakes: a local file is always exact, so it is not
// offered, and --remove offers the pinned entry.
func TestPinPickerOffersWhatPinTakes(t *testing.T) {
	t.Parallel()
	p := servedPack(t, twin(t))
	for _, args := range [][]string{{"add", "mr:twin"}, {"add", "mine.jar"}, {"pin", "twin"}} {
		if code, _, stderr := p.run(args...); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, stderr)
		}
	}
	p.env.Interactive, p.env.StdinTerminal, p.env.Stdin = true, true, strings.NewReader("1\n")
	code, stdout, stderr := p.run("pin", "--remove")
	if code != 0 || !strings.Contains(stdout, "twin is no longer pinned") || strings.Contains(stderr, "mine") {
		t.Fatalf("exit %d: %s%s", code, stdout, stderr)
	}
}

// TestCapturePicker: capture without a path copies what is picked; no pick only
// lists, as it does without prompts.
func TestCapturePicker(t *testing.T) {
	t.Parallel()
	p := newEditPack(t)
	if code, _, stderr := p.run("install"); code != 0 {
		t.Fatalf("install: exit %d: %s", code, stderr)
	}
	config := filepath.Join(p.dir, "run", "client", "config")
	if err := os.MkdirAll(config, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.toml", "b.toml"} {
		if err := os.WriteFile(filepath.Join(config, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	captured := func(name string) bool {
		found, err := filepath.Glob(filepath.Join(p.dir, "files", "*", "config", name))
		return err == nil && len(found) == 1
	}
	p.env.Interactive, p.env.StdinTerminal, p.env.Stdin = true, true, strings.NewReader("\n")
	if code, stdout, stderr := p.run("capture"); code != 0 || !strings.Contains(stdout, "config/a.toml") || captured("*") {
		t.Fatalf("no pick: exit %d: %s%s", code, stdout, stderr)
	}
	p.env.Stdin = strings.NewReader("2\n")
	code, stdout, stderr := p.run("capture")
	if code != 0 || !strings.Contains(stdout, "Copied 1 files") || !captured("b.toml") || captured("a.toml") {
		t.Fatalf("one pick: exit %d: %s%s", code, stdout, stderr)
	}
}
