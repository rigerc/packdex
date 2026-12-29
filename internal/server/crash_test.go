package server

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCrashReasons(t *testing.T) {
	ordinary := "---- Minecraft Crash Report ----\r\nDescription: Ticking entity\r\n\r\n" +
		"java.lang.NullPointerException: \x1b[31mboom\x1b[0m\x07\u202e\r\n\tat a.b(C.java:1)\r\n"
	want := []string{"Ticking entity: java.lang.NullPointerException: boom"}
	if got := crashReasons(ordinary); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	var many strings.Builder
	for i := range 30 {
		fmt.Fprintf(&many, "\tFailure Message: mod %d %s\n\tFailure message: again\n", i, strings.Repeat("é", 2*maxTextRune))
	}
	got := crashReasons(many.String())
	if len(got) != maxReasons || utf8.RuneCountInString(got[0]) != maxTextRune || !utf8.ValidString(got[0]) {
		t.Errorf("got %d reasons", len(got))
	}
	for _, empty := range []string{"", "nothing to see", "Description: \n"} {
		if got := crashReasons(empty); got != nil {
			t.Errorf("%q gave %q", empty, got)
		}
	}
}

func TestNewReport(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, crashDir, "crash-a.txt")
	write(t, name, "first")
	write(t, filepath.Join(dir, crashDir, "crash-\x1b.txt"), "a name that would be printed")
	write(t, filepath.Join(dir, crashDir, "notes.txt"), "not a report")
	before := crashReports(dir)
	if got := newReport(dir, before); got != "" {
		t.Errorf("nothing is new: %q", got)
	}
	write(t, name, "written again, so longer")
	if got := newReport(dir, before); got != "crash-reports/crash-a.txt" {
		t.Errorf("got %q", got)
	}
	write(t, name, strings.Repeat("x", 2*crashLimit))
	if got := readReport(dir, "crash-reports/crash-a.txt"); len(got) != crashLimit {
		t.Errorf("read %d bytes", len(got))
	}
}

func TestReportLinksAreNotFollowed(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "crash-secret.txt")
	write(t, secret, "Description: secret")
	write(t, filepath.Join(dir, crashDir, "keep"), "")
	link := filepath.Join(dir, crashDir, "crash-link.txt")
	if err := os.Symlink(secret, link); err != nil {
		t.Skip("cannot make links here:", err)
	}
	if got := newReport(dir, nil); got != "" || readReport(dir, "crash-reports/crash-link.txt") != "" {
		t.Errorf("followed a link: %q", got)
	}
	other := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(other, crashDir)); err != nil {
		t.Fatal(err)
	}
	if got := newReport(other, nil); got != "" {
		t.Errorf("followed a linked folder: %q", got)
	}
}
