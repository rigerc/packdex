package pkgio

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
)

// curseMeta is a packwiz metafile of a CurseForge file.
func curseMeta(filename, format, hash string, project int, more string) string {
	return fmt.Sprintf(`name = "X"
filename = %q
%s
[download]
hash-format = %q
hash = %q
mode = "metadata:curseforge"
[update.curseforge]
file-id = %d
project-id = %d
`, filename, more, format, hash, project*10, project)
}

// packwizPack writes a packwiz pack without hashes in its index.
func packwizPack(t *testing.T, options string, files map[string]string) string {
	t.Helper()
	all := map[string]string{
		"pack.toml": "name = \"PW\"\nversion = \"1\"\n[index]\nfile = \"index.toml\"\n[versions]\nminecraft = \"1.21.1\"\nneoforge = \"21.1.200\"\n" + options,
	}
	index := "hash-format = \"sha256\"\n"
	for _, name := range sortedKeys(files) {
		all[name] = files[name]
		index += fmt.Sprintf("[[files]]\nfile = %q\nmetafile = %v\n", name, strings.HasSuffix(name, ".pw.toml"))
	}
	all["index.toml"] = index
	dir := t.TempDir()
	writeFiles(t, dir, all)
	return dir
}

func withoutKey(t *testing.T, f fixtures) ImportOptions {
	t.Helper()
	o := f.options(t)
	o.CurseForge = nil
	return o
}

func TestImportPackwizWithoutKey(t *testing.T) {
	f := newFixtures(t)
	f.modrinth.add(t, "LIBLIBLI", "VERSLIBL", "lib", "lib.jar", model.TypeMod, model.SideBoth)
	f.modrinth.add(t, "JEIJEIJE", "VERSJEIJ", "jei", "jei.jar", model.TypeMod, model.SideBoth)
	f.modrinth.releases[0].Minecraft = []string{"1.21", "1.21.1"}
	f.modrinth.releases[1].Minecraft = []string{"1.20.6", "1.21"}
	f.modrinth.releases[1].Dependencies = append(f.modrinth.releases[1].Dependencies, dependencyOn("LIBLIBLI"))

	sha1 := func(name string) string { return hashesOf(t, content(name)).SHA1 }
	im := imported(t, packwizPack(t, "[options]\nacceptable-game-versions = [\"1.20.6\", \"24w01a\", \"1.21\", \"1.21.1\"]\n", map[string]string{
		// CurseForge may name the file differently, and packwiz may write the hash in capitals.
		"mods/jei.pw.toml":  curseMeta("jei-cf.jar", "sha1", strings.ToUpper(sha1("jei.jar")), 50, "side = \"client\""),
		"mods/lib.pw.toml":  curseMeta("lib.jar", "sha512", hashesOf(t, content("lib.jar")).SHA512, 51, "pin = true"),
		"mods/only.pw.toml": curseMeta("only.jar", "sha1", sha1("only.jar"), 52, "side = \"server\"\n[option]\noptional = true\ndescription = \"Nice\""),
		"mods/old.pw.toml":  curseMeta("old.jar", "murmur2", "123", 53, ""),
	}), withoutKey(t, f))
	if err := im.Write(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	m, l := im.Manifest, im.Lock

	if m.Format != 2 || !slices.Equal(m.AcceptMinecraft, []string{"1.21", "1.20.6"}) {
		t.Errorf("format %d accepts %v", m.Format, m.AcceptMinecraft)
	}
	e := l.Entries["jei"]
	cf := e.Files[model.CurseForge]
	if e.Source != model.Modrinth || e.Pairing != model.PairSHA1 || e.File().FileID != "VERSJEIJ" || e.File().Filename != "jei-cf.jar" ||
		e.Minecraft != "1.21" || l.Entries["lib"].Minecraft != "" || cf.ProjectID != "50" || cf.FileID != "500" || cf.Filename != "jei-cf.jar" || cf.Size != e.File().Size || cf.Hashes.SHA1 != sha1("jei.jar") {
		t.Errorf("jei %+v", e)
	}
	if !slices.Equal(e.Dependencies, []string{"lib"}) || m.Mods["jei"].Side != model.SideClient || m.Mods["jei"].Pin != "" {
		t.Errorf("jei depends on %v, %+v", e.Dependencies, m.Mods["jei"])
	}
	if m.Mods["lib"].Pin != "VERSLIBL" || l.Entries["lib"].Pairing != model.PairSHA1 {
		t.Errorf("lib %+v", m.Mods["lib"])
	}

	only := m.Mods["only"]
	if only.Source != model.CurseForge || only.CurseForge != "52" || only.Pin != "520" || only.Side != model.SideServer || !only.Optional || only.StartsOn() {
		t.Errorf("only %+v", only)
	}
	if want := []string{"old", "only"}; !slices.Equal(im.Unlocked, want) || !slices.Equal(lock.Compare(l, m).Added, want) || len(l.Entries) != 2 {
		t.Errorf("unlocked %v, lock has %d", im.Unlocked, len(l.Entries))
	}
	if len(f.fetcher.asked) != 0 {
		t.Errorf("downloaded %v", f.fetcher.asked)
	}
	var said []string
	for _, w := range im.Warnings {
		said = append(said, string(w.Code)+" "+w.Message)
	}
	for _, want := range []string{"key_missing", "old, only", `not releases, which were dropped: "24w01a"`, "descriptions"} {
		if !strings.Contains(strings.Join(said, "\n"), want) {
			t.Errorf("no warning with %q in %v", want, said)
		}
	}
}

func TestImportPackwizWithoutKeyOtherFolder(t *testing.T) {
	f := newFixtures(t)
	f.modrinth.add(t, "PACKPACK", "VERSPACK", "data", "data.zip", model.TypeMod, model.SideBoth)
	known := curseMeta("data.zip", "sha1", hashesOf(t, content("data.zip")).SHA1, 60, "")
	im := imported(t, packwizPack(t, "", map[string]string{"datapacks/data.pw.toml": known}), withoutKey(t, f))
	if len(im.Files) != 1 || im.Files[0].Path != "files/common/datapacks/data.zip" || len(im.Unlocked) != 0 {
		t.Errorf("files %v, unlocked %v", im.Files, im.Unlocked)
	}

	// What can neither be downloaded nor written down must not go missing.
	unknown := curseMeta("other.zip", "sha1", hashesOf(t, content("other.zip")).SHA1, 61, "")
	_, err := Import(context.Background(), packwizPack(t, "", map[string]string{"datapacks/other.pw.toml": unknown}), withoutKey(t, f))
	if model.CodeOf(err) != model.CodeKeyMissing {
		t.Errorf("got %v", err)
	}
}

func TestImportPackwizUnlockedPathClash(t *testing.T) {
	dir := packwizPack(t, "", map[string]string{
		"mods/only.pw.toml": curseMeta("only.jar", "sha1", strings.Repeat("a", 40), 52, ""),
		"mods/only.jar":     "other",
	})
	if _, err := Import(context.Background(), dir, withoutKey(t, newFixtures(t))); model.CodeOf(err) != model.CodeImportInvalid {
		t.Errorf("got %v", err)
	}
}
