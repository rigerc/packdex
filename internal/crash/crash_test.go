package crash

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCrashReasons(t *testing.T) {
	ordinary := "---- Minecraft Crash Report ----\r\nDescription: Ticking entity\r\n\r\n" +
		"java.lang.NullPointerException: \x1b[31mboom\x1b[0m\x07\u202e\r\n\tat a.b(C.java:1)\r\n"
	want := []string{"Ticking entity: java.lang.NullPointerException: boom"}
	if got := Reasons(ordinary); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	var many strings.Builder
	for i := range 30 {
		fmt.Fprintf(&many, "\tFailure Message: mod %d %s\n\tFailure message: again\n", i, strings.Repeat("é", 2*MaxText))
	}
	got := Reasons(many.String())
	if len(got) != maxReasons || utf8.RuneCountInString(got[0]) != MaxText || !utf8.ValidString(got[0]) {
		t.Errorf("got %d reasons", len(got))
	}
	for _, empty := range []string{"", "nothing to see", "Description: \n"} {
		if got := Reasons(empty); got != nil {
			t.Errorf("%q gave %q", empty, got)
		}
	}
}

func TestNewReport(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, crashDir, "crash-a.txt")
	write(t, name, "first")
	if runtime.GOOS != "windows" { // where no file can have such a name
		write(t, filepath.Join(dir, crashDir, "crash-\x1b.txt"), "a name that would be printed")
	}
	write(t, filepath.Join(dir, crashDir, "notes.txt"), "not a report")
	before := List(dir)
	if got := Newest(dir, before); got != "" {
		t.Errorf("nothing is new: %q", got)
	}
	write(t, name, "written again, so longer")
	if got := Newest(dir, before); got != "crash-reports/crash-a.txt" {
		t.Errorf("got %q", got)
	}
	write(t, name, strings.Repeat("x", 2*crashLimit))
	if got := Read(dir, "crash-reports/crash-a.txt"); len(got) != crashLimit {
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
	if got := Newest(dir, nil); got != "" || Read(dir, "crash-reports/crash-link.txt") != "" {
		t.Errorf("followed a link: %q", got)
	}
	other := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(other, crashDir)); err != nil {
		t.Fatal(err)
	}
	if got := Newest(other, nil); got != "" {
		t.Errorf("followed a linked folder: %q", got)
	}
}

// What Fabric Loader 0.20.1 and Quilt Loader 0.30.2 print and write.
func TestLoaderRefusals(t *testing.T) {
	var f FailureReader
	for _, line := range []string{
		"[23:59:19] [main/ERROR]: Incompatible mods found!", "- not yet",
		"net.fabricmc.loader.impl.FormattedException: Some of your mods are incompatible with the game or each other!",
		"A potential solution has been determined, this may resolve your problem:",
		"- Install missing-mod, version 2.0 or later.", "- Install fabric-api, any version.",
		"More details:",
		"- Mod 'probe' (probe) 1.0.0 requires version 2.0 or later of missing-mod, which is missing!",
		"- Mod 'probe' (probe) 1.0.0 requires any version of fabric-api, which is missing!",
		"at net.fabricmc.loader.impl.FormattedException.ofLocalized(FormattedException.java:51)", "- not any more",
	} {
		f.Read(line)
	}
	want := []string{
		"Mod 'probe' (probe) 1.0.0 requires version 2.0 or later of missing-mod, which is missing!",
		"Mod 'probe' (probe) 1.0.0 requires any version of fabric-api, which is missing!",
	}
	if !slices.Equal(f.Reasons(), want) {
		t.Errorf("fabric: %q", f.Reasons())
	}
	report := "---- Quilt Loader: Failed to load ----\nDate/Time: x\nQuilt Loader Version: 0.30.2\n\n-- Error 1 --\n\n" +
		"probe requires any version of fabric-api, which is missing!\n\nprobe is loaded from <mods>/probe.jar\n\n\n-- Error 2 --\n\n" +
		"probe requires version [2.0, ∞) of missing-mod, which is missing!\n\n-- Plugin State --\n\nCycle number = 1\n"
	want = []string{"probe requires any version of fabric-api, which is missing!", "probe requires version [2.0, ∞) of missing-mod, which is missing!"}
	if got := Reasons(report); !slices.Equal(got, want) {
		t.Errorf("quilt: %q", got)
	}
}

func TestReportOfAMissingDependency(t *testing.T) {
	data := Read("testdata", "crash-missing-dependency.txt")
	want := []string{
		"Mod jei requires mezz_config 0.6.10 or above, and below 1.0.0; Currently, mezz_config is not installed",
		"Suspected mod: jei (jei-1.21.1-neoforge-19.76.1.484.jar)",
	}
	if got := Reasons(data); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	if got := SuspectedMods(data); !slices.Equal(got, []string{"jei (jei-1.21.1-neoforge-19.76.1.484.jar)"}) {
		t.Errorf("suspects %q", got)
	}
}

func TestNewestOfTwo(t *testing.T) {
	dir := t.TempDir()
	before := List(dir)
	older := filepath.Join(dir, crashDir, "crash-b.txt")
	write(t, older, "old")
	write(t, filepath.Join(dir, crashDir, "crash-a.txt"), "new")
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(older, past, past); err != nil {
		t.Fatal(err)
	}
	if got := Newest(dir, before); got != "crash-reports/crash-a.txt" {
		t.Errorf("got %q", got)
	}
}

func TestUnreadableReports(t *testing.T) {
	dir := t.TempDir()
	for _, folder := range []string{dir, filepath.Join(dir, "missing")} {
		if got := List(folder); len(got) != 0 || Read(folder, "crash-reports/crash-a.txt") != "" {
			t.Errorf("%s: %v", folder, got)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, crashDir), 0o750); err != nil {
		t.Fatal(err)
	}
	if got := Read(dir, crashDir); got != "" {
		t.Errorf("read a folder: %q", got)
	}
}

func write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
