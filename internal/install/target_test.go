package install

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestSelectTarget(t *testing.T) {
	root := t.TempDir()
	packDir := filepath.Join(root, "work", "pack")
	other := filepath.Join(root, "instance")
	put(t, packDir, map[string]string{"files/common/a": "a", "jars/b": "b"})
	query := func(to, packDir, remembered string) TargetQuery {
		var l Local
		l = l.Set(model.SideClient, remembered)
		return TargetQuery{Side: model.SideClient, To: to, PackDir: packDir, Local: l, WorkDir: root, Resolver: nil}
	}
	good := []struct {
		q    TargetQuery
		want string
		rule TargetOrigin
	}{
		{query("instance", packDir, "/elsewhere"), other, TargetFlag},
		{query("", packDir, other), other, TargetRemembered},
		{query("", packDir, ""), filepath.Join(packDir, "run", "client"), TargetRun},
		{query("", "", other), root, TargetCurrent},
	}
	for _, tc := range good {
		got, err := SelectTarget(tc.q)
		if err != nil || got.Dir != tc.want || got.Origin != tc.rule {
			t.Errorf("got %+v, %v; want %s %s", got, err, tc.want, tc.rule)
		}
	}
	bad := []string{
		packDir, filepath.Dir(packDir), root, string(filepath.Separator),
		filepath.Join(packDir, "files"), filepath.Join(packDir, "files", "common", "x"), filepath.Join(packDir, "Jars"),
	}
	for name, to := range map[string]string{"to-pack": packDir, "to-files": filepath.Join(packDir, "files"), "to-parent": filepath.Dir(packDir)} {
		link := filepath.Join(root, name)
		if err := os.Symlink(to, link); err == nil {
			bad = append(bad, link, filepath.Join(link, "."))
		}
	}
	for _, to := range bad {
		_, err := SelectTarget(query(to, packDir, ""))
		if model.CodeOf(err) != model.CodeUsage {
			t.Errorf("%s was accepted: %v", to, err)
		}
	}
}

func TestSelectTargetRefusesLinkedRunFolder(t *testing.T) {
	for _, linked := range []string{"run", "run/client"} {
		root := t.TempDir()
		packDir, victim := filepath.Join(root, "pack"), filepath.Join(root, "victim")
		put(t, root, map[string]string{"victim/keep": "x", "pack/packdex.toml": ""})
		link := filepath.Join(packDir, filepath.FromSlash(linked))
		if err := os.MkdirAll(filepath.Dir(link), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(victim, link); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		q := TargetQuery{Side: model.SideClient, To: "", PackDir: packDir, Local: Local{}, WorkDir: root, Resolver: nil}
		if _, err := SelectTarget(q); model.CodeOf(err) != model.CodeUnsafePath {
			t.Errorf("%s as a link was accepted: %v", linked, err)
		}
		q.To = link
		if _, err := SelectTarget(q); err != nil {
			t.Errorf("--to through a link the user named was refused: %v", err)
		}
	}
}

func TestLocalRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if l, err := ReadLocal(dir); err != nil || l != (Local{}) {
		t.Fatalf("missing file: %+v %v", l, err)
	}
	var l Local
	l = l.Set(model.SideClient, filepath.Join(dir, "c")).Set(model.SideServer, filepath.Join(dir, `it's "s"`))
	if err := WriteLocal(dir, l); err != nil {
		t.Fatal(err)
	}
	got, err := ReadLocal(dir)
	if err != nil || got.Client != l.Client || got.Server != l.Server || got.Format != 1 {
		t.Fatalf("got %+v %v", got, err)
	}
	for content, code := range map[string]model.Code{
		"format = 2\n":                   model.CodeFormatTooNew,
		"format = 1\nextra = 2\n":        model.CodeManifestInvalid,
		"format = 1\nclient = \"rel\"\n": model.CodeManifestInvalid,
		"client = \"/x\"\n":              model.CodeManifestInvalid,
	} {
		put(t, dir, map[string]string{".packdex/local.toml": content})
		_, err := ReadLocal(dir)
		wantCode(t, err, code)
	}
}
