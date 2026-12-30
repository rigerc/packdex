package cli_test

import (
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
