package pkgio

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/resolve"
)

// overrideDir maps a folder of an archive to a side of files/.
type overrideDir struct {
	prefix string
	side   model.Side
}

func (d overrideDir) folder() string {
	if d.side == model.SideBoth {
		return "common"
	}
	return string(d.side)
}

// packFile is a jar or pack found in an override folder.
type packFile struct {
	gamePath string
	typ      model.Type
	staged   string
	side     model.Side
	hashes   model.Hashes
	size     int64
}

// entryType reports the type of a game path that an entry can describe.
func entryType(gamePath string) (model.Type, bool) {
	folder, name, _ := strings.Cut(gamePath, "/")
	if name == "" || strings.Contains(name, "/") {
		return "", false
	}
	ext := strings.ToLower(path.Ext(name))
	for _, t := range model.Types() {
		want := ".zip"
		if t == model.TypeMod {
			want = ".jar"
		}
		if folder == t.Folder() {
			return t, ext == want
		}
	}
	return "", false
}

// overrides stages the override folders. Jars and packs are looked up on
// Modrinth; the rest becomes files/.
func (b *builder) overrides(ctx context.Context, dirs []overrideDir) error {
	var found []*packFile
	seen := map[string]*packFile{}
	for _, dir := range dirs {
		for _, name := range b.src.names() {
			gamePath, ok := strings.CutPrefix(name, dir.prefix+"/")
			if !ok || ignoredFile(path.Base(name)) {
				continue
			}
			if err := model.CheckRelPath(gamePath); err != nil {
				return err
			}
			staged, err := b.extract(name)
			if err != nil {
				return err
			}
			typ, ok := entryType(gamePath)
			if !ok {
				if err := b.keep("files/"+dir.folder()+"/"+gamePath, staged); err != nil {
					return err
				}
				continue
			}
			hashes, size, err := jar.HashFile(staged)
			if err != nil {
				return fmt.Errorf("hash %s: %w", name, err)
			}
			folded := model.FoldPath(gamePath)
			if other, ok := seen[folded]; ok {
				if other.hashes.SHA512 != hashes.SHA512 {
					return invalid("the override folders hold different versions of %s", gamePath)
				}
				if other.side != dir.side {
					other.side = model.SideBoth
				}
				continue
			}
			f := &packFile{gamePath: gamePath, typ: typ, staged: staged, side: dir.side, hashes: hashes, size: size}
			seen[folded] = f
			found = append(found, f)
		}
	}
	return b.addPackFiles(ctx, found)
}

func (b *builder) addPackFiles(ctx context.Context, found []*packFile) error {
	if len(found) == 0 {
		return nil
	}
	keys := make([]model.Hashes, len(found))
	for i, f := range found {
		keys[i] = model.Hashes{SHA1: f.hashes.SHA1, SHA512: f.hashes.SHA512, Fingerprint: 0}
	}
	releases, err := b.opts.Modrinth.ByHash(ctx, keys)
	if err != nil {
		return fmt.Errorf("look up files by hash: %w", err)
	}
	var ids []string
	for _, r := range releases {
		ids = append(ids, r.File.ProjectID)
	}
	projects, err := lookupProjects(ctx, b.opts.Modrinth, ids)
	if err != nil {
		return err
	}
	for i, f := range found {
		release, ok := releases[keys[i]]
		// An entry already installed there from the pack's list wins nothing:
		// the same content is simply dropped.
		if other, taken := b.paths[model.FoldPath(f.gamePath)]; taken {
			if e, isEntry := b.out.Lock.Entries[other]; isEntry && e.File().Hashes.SHA512 == f.hashes.SHA512 {
				continue
			}
		}
		if ok && release.File.URL != "" {
			if err := b.addMatched(f, release, projects[release.File.ProjectID]); err != nil {
				return err
			}
			continue
		}
		if err := b.addUnmatched(f); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) addMatched(f *packFile, release platform.Release, project platform.Project) error {
	ref := release.File
	ref.Source = model.Modrinth
	ref.Filename = path.Base(f.gamePath)
	ref.Size = f.size
	ref.Hashes = model.Hashes{SHA1: f.hashes.SHA1, SHA512: f.hashes.SHA512, Fingerprint: 0}
	typ := f.typ
	if project.Type != "" {
		typ = project.Type
	}
	if typ != f.typ {
		return b.keepFile(f)
	}
	wanted := f.side
	if wanted == model.SideBoth {
		wanted = "" // the common folder says nothing about the side
	}
	slug := project.Slug
	if slug == "" {
		slug = stem(f.gamePath)
	}
	in := newIncoming(typ, slug, project.Name, release.Version, ref, project.Side, wanted)
	in.entry.License, in.deps = project.License, release.Dependencies
	_, err := b.add(in)
	return err
}

// addUnmatched turns an unknown mod jar into a local entry. Other unknown
// packs stay ordinary files, since local entries live in jars/.
func (b *builder) addUnmatched(f *packFile) error {
	if f.typ != model.TypeMod {
		return b.keepFile(f)
	}
	name := path.Base(f.gamePath)
	var ref model.FileRef
	ref.Source, ref.Path, ref.Filename, ref.Size = model.Local, "jars/"+name, name, f.size
	ref.Hashes = model.Hashes{SHA1: "", SHA512: f.hashes.SHA512, Fingerprint: 0}
	wanted := f.side
	if wanted == model.SideBoth {
		wanted = ""
	}
	in := newIncoming(f.typ, stem(name), "", "", ref, "", wanted)
	in.rule.Path = ref.Path
	// A jar without readable metadata is still a usable file.
	if read, err := jar.Read(f.staged, b.out.Manifest.Loader.Name); err == nil {
		resolve.ReadInto(&in.entry, b.out.Manifest.Loader.Name, read)
	}
	if _, err := b.add(in); err != nil {
		return err
	}
	return b.keep(ref.Path, f.staged)
}

func (b *builder) keepFile(f *packFile) error {
	dir := overrideDir{prefix: "", side: f.side}
	return b.keep("files/"+dir.folder()+"/"+f.gamePath, f.staged)
}

func stem(name string) string {
	base := path.Base(name)
	return strings.TrimSuffix(base, path.Ext(base))
}
