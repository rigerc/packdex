package model

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidKey(t *testing.T) {
	for _, k := range []string{"a", "0", "jei", "a-b_c", strings.Repeat("a", 64)} {
		if !ValidKey(k) {
			t.Errorf("ValidKey(%q) = false", k)
		}
	}
	for _, k := range []string{"", "-a", "_a", "A", "a.b", "a b", "é", strings.Repeat("a", 65)} {
		if ValidKey(k) {
			t.Errorf("ValidKey(%q) = true", k)
		}
	}
}

func TestKeyFromSlug(t *testing.T) {
	long := strings.Repeat("a", 70)
	tests := []struct {
		slug  string
		taken []string
		want  string
	}{
		{"Sodium", nil, "sodium"},
		{"  Just Enough Items (JEI) ", nil, "just-enough-items-jei"},
		{"_x_", nil, "x_"},
		{"a..b", nil, "a-b"},
		{"sodium", []string{"sodium", "sodium-2"}, "sodium-3"},
		{long, nil, long[:64]},
		{long, []string{long[:64]}, long[:62] + "-2"},
	}
	for _, tt := range tests {
		got, err := KeyFromSlug(tt.slug, func(k string) bool {
			for _, used := range tt.taken {
				if used == k {
					return true
				}
			}
			return false
		})
		if err != nil || got != tt.want || !ValidKey(got) {
			t.Errorf("KeyFromSlug(%q) = %q, %v; want %q", tt.slug, got, err, tt.want)
		}
	}
	if _, err := KeyFromSlug("!!!", func(string) bool { return false }); CodeOf(err) != CodeUsage {
		t.Errorf("empty slug: %v", err)
	}
}

func TestCheckRelPath(t *testing.T) {
	good := []string{"mods/a.jar", "config/x/y.toml", "a", ".minecraft/x", "mods/.packdex", "com10", "console.txt", "nul-mod.jar", "a b/c+d [1].jar", strings.Repeat("a", 400)}
	bad := []string{
		"", "/a", "a/", "a//b", ".", "..", "a/../b", "./a", `a\b`, "C:/x", "a:b", "a\x00", "a\nb", "a\x7f", "a*", "a?", `a"`, "a<", "a>", "a|",
		"a./b", "a /b", "a.", "a ", "CON", "nul", "Aux.txt", "prn.tar.gz", "mods/com1.jar", "lPt9", "NUL .txt", "com¹",
		".packdex/x", ".PackDex/state.json", ".packdex", "a\xff", strings.Repeat("a", 401),
	}
	for _, p := range good {
		if err := CheckRelPath(p); err != nil {
			t.Errorf("CheckRelPath(%q): %v", p, err)
		}
	}
	for _, p := range bad {
		if err := CheckRelPath(p); CodeOf(err) != CodeUnsafePath {
			t.Errorf("CheckRelPath(%q) = %v, want unsafe_path", p, err)
		}
	}
}

func TestCheckFilename(t *testing.T) {
	for _, n := range []string{"a.jar", ".hidden", ".packdex", strings.Repeat("é", 255)} {
		if err := CheckFilename(n); err != nil {
			t.Errorf("CheckFilename(%q): %v", n, err)
		}
	}
	for _, n := range []string{"", ".", "..", "a/b", "con.jar", "a.", "\xff", strings.Repeat("a", 256)} {
		if err := CheckFilename(n); CodeOf(err) != CodeUnsafePath {
			t.Errorf("CheckFilename(%q) = %v", n, err)
		}
	}
}

func TestFoldPath(t *testing.T) {
	for _, pair := range [][2]string{{"Mods/A.JAR", "mods/a.jar"}, {"ſ", "S"}, {"Σ", "ς"}} {
		if FoldPath(pair[0]) != FoldPath(pair[1]) {
			t.Errorf("FoldPath(%q) != FoldPath(%q)", pair[0], pair[1])
		}
	}
}

func symlink(t testing.TB, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

// linkTree returns a root reached through a symlink, holding links that stay
// inside it and links that leave it.
func linkTree(t testing.TB) string {
	t.Helper()
	base := t.TempDir()
	realRoot, outside := filepath.Join(base, "real"), filepath.Join(base, "outside")
	for _, d := range []string{filepath.Join(realRoot, "mods"), filepath.Join(realRoot, ".packdex"), outside} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(base, "root")
	symlink(t, realRoot, root)
	symlink(t, outside, filepath.Join(realRoot, "out"))
	symlink(t, "mods", filepath.Join(realRoot, "in"))
	symlink(t, "../../outside", filepath.Join(realRoot, "mods", "up"))
	symlink(t, filepath.Join(base, "nowhere"), filepath.Join(realRoot, "dangling"))
	symlink(t, ".packdex", filepath.Join(realRoot, "tool"))
	symlink(t, "in/up", filepath.Join(realRoot, "chain"))
	if err := os.WriteFile(filepath.Join(realRoot, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestSafeJoin(t *testing.T) {
	root := linkTree(t)
	for _, rel := range []string{"mods/a.jar", "in/a.jar", "new/deep/a.jar", "file", "file/below", "in"} {
		got, err := SafeJoin(root, rel)
		if err != nil || got != filepath.Join(root, filepath.FromSlash(rel)) {
			t.Errorf("SafeJoin(%q) = %q, %v", rel, got, err)
		}
	}
	for _, rel := range []string{"out", "out/a", "mods/up/a", "in/up/a", "chain/a", "dangling", "dangling/a", "tool/x", "../a", "/etc/passwd"} {
		if _, err := SafeJoin(root, rel); CodeOf(err) != CodeUnsafePath {
			t.Errorf("SafeJoin(%q) = %v, want unsafe_path", rel, err)
		}
	}
	missing := filepath.Join(root, "not", "yet")
	if _, err := SafeJoin(missing, "a"); err != nil {
		t.Errorf("missing root: %v", err)
	}
}

func FuzzSafeJoin(f *testing.F) {
	for _, s := range []string{"mods/a", "out/x", "in/up/y", "../..", "a/./b", "chain", `..\..`, "mods/up", "in//x", "out/../x"} {
		f.Add(s)
	}
	root := linkTree(f)
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, rel string) {
		got, err := SafeJoin(root, rel)
		if err != nil {
			return
		}
		if !strings.HasPrefix(got, root+string(filepath.Separator)) {
			t.Fatalf("%q escaped to %q", rel, got)
		}
		// The deepest existing ancestor must resolve inside the real root.
		for p := got; p != root; p = filepath.Dir(p) {
			resolved, err := filepath.EvalSymlinks(p)
			if err != nil {
				continue
			}
			if resolved != realRoot && !strings.HasPrefix(resolved, realRoot+string(filepath.Separator)) {
				t.Fatalf("%q resolves to %q", rel, resolved)
			}
			break
		}
	})
}

func TestCheckMinecraft(t *testing.T) {
	for _, v := range []string{"1.20.1", "1.20.6", "1.21", "1.21.1", "26.1", "26.1.2"} {
		if err := CheckMinecraft(v); err != nil {
			t.Errorf("CheckMinecraft(%q): %v", v, err)
		}
	}
	for _, v := range []string{"", "1.20", "1.20.0", "1.19.4", "2.0", "21.1", "1.21-pre1", "24w14a", "1", "1.21.1.1", " 1.21", "1.+21", "1.999999"} {
		if err := CheckMinecraft(v); CodeOf(err) != CodeManifestInvalid {
			t.Errorf("CheckMinecraft(%q) = %v", v, err)
		}
	}
}

func TestLoaderLine(t *testing.T) {
	for minecraft, want := range map[string]string{
		"1.20.1": "47.1", "1.20.2": "20.2", "1.20.4": "20.4", "1.20.6": "20.6",
		"1.21": "21.0", "1.21.0": "21.0", "1.21.1": "21.1", "1.21.10": "21.10",
		"26.1": "26.1.0", "26.1.2": "26.1.2",
	} {
		got, err := LoaderLine(minecraft)
		if err != nil || got != want {
			t.Errorf("LoaderLine(%q) = %q, %v; want %q", minecraft, got, err, want)
		}
	}
	for _, v := range []string{"", "1.20", "1.19.4", "24w14a", "2.0", "1.20.1x"} {
		if _, err := LoaderLine(v); CodeOf(err) != CodeManifestInvalid {
			t.Errorf("LoaderLine(%q) = %v", v, err)
		}
	}
}

func TestCheckLoaderVersion(t *testing.T) {
	for _, pair := range [][2]string{
		{"1.20.1", "47.1.106"}, {"1.20.1", "47.1.106-beta"}, {"1.20.2", "20.2.86"}, {"1.20.4", "20.4.247"},
		{"1.21", "21.0.167"}, {"1.21.1", "21.1.269"}, {"1.21.8", "21.8.57"},
		{"26.1", "26.1.0.0"}, {"26.1.2", "26.1.2.130"},
	} {
		if err := CheckLoaderVersion(pair[0], pair[1]); err != nil {
			t.Errorf("CheckLoaderVersion(%q, %q): %v", pair[0], pair[1], err)
		}
	}
	for _, pair := range [][2]string{
		{"1.21.1", "20.6.88"}, {"1.21.1", "21.0.167"}, {"1.21.1", "21.2.1-beta"},
		{"1.20.1", "21.1.269"}, {"26.1", "21.1.269"}, {"26.1", "26.1.2.130"}, {"26.1.1", "26.1.2.130"}, {"26.1.2", "26.1.2"},
		{"1.21.1", ""}, {"1.21.1", "latest"}, {"1.21.1", "21.1"}, {"1.21.1", "21.1.269.0.1"},
		{"1.21.1", "21.1.x"}, {"1.19.2", "43.0.0"},
	} {
		if err := CheckLoaderVersion(pair[0], pair[1]); CodeOf(err) != CodeManifestInvalid {
			t.Errorf("CheckLoaderVersion(%q, %q) = %v", pair[0], pair[1], err)
		}
	}
}
