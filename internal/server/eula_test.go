package server

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestEULAAccepted(t *testing.T) {
	for text, want := range map[string]bool{
		"eula=true\n":                 true,
		"#c\r\n  eula : TRUE\r\n":     true,
		"eula true":                   true,
		"eula=false\neula=true\n":     true,
		"eula=true\neula=false\n":     false,
		"eula=tr\\\n  ue\n":           true,
		"#eula=true\n":                false,
		"EULA=true\n":                 false,
		"eula=yes\n":                  false,
		"a=true\neula=${a}\n":         false,
		"eula=true \n":                false, // Java keeps the space and reads "false"
		"\ufeffeula=true\n":           false,
		"eula=true\nbroken=\\uZZZZ\n": false,
		"other=${missing}\neula=true": true,
		"":                            false,
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, eulaFile), text)
		got, err := EULAAccepted(dir)
		if err != nil || got != want {
			t.Errorf("%q: %v %v", text, got, err)
		}
	}
	if got, err := EULAAccepted(t.TempDir()); got || err != nil {
		t.Errorf("missing: %v %v", got, err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, eulaFile), 0o750); err != nil {
		t.Fatal(err)
	}
	if got, err := EULAAccepted(dir); got || model.CodeOf(err) != model.CodeInternal || err == nil {
		t.Errorf("folder: %v %v", got, err)
	}
}

func TestAcceptEULA(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, eulaFile)
	for range 2 { // new, then over an existing one
		if err := AcceptEULA(dir); err != nil {
			t.Fatal(err)
		}
		if got, err := EULAAccepted(dir); !got || err != nil {
			t.Fatalf("not accepted: %v %v", got, err)
		}
		write(t, name, "eula=false\n")
		if err := AcceptEULA(dir); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(name)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
		t.Errorf("mode: %v %v", info.Mode(), err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Errorf("left behind: %v %v", entries, err)
	}
	if err := AcceptEULA(filepath.Join(dir, "absent")); err == nil {
		t.Error("no error for a missing folder")
	}
}

func TestAcceptEULARefusesALink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "elsewhere")
	write(t, target, "untouched")
	if err := os.Symlink(target, filepath.Join(dir, eulaFile)); err != nil {
		t.Skip("cannot make links here:", err)
	}
	if err := AcceptEULA(dir); model.CodeOf(err) != model.CodeUnsafePath {
		t.Errorf("error %v", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "untouched" { //nolint:gosec // a test file
		t.Errorf("target: %q %v", data, err)
	}
}
