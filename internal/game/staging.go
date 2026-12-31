package game

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

const (
	stagePrefix = ".installing-"
	noteSuffix  = ".loader.json"
)

// stage makes a folder of its own for the loader's installer, which writes into
// files in place: in the shared folder that would change the files of other
// prepared versions, or of a game that runs. It holds what the installer needs
// and the libraries it would otherwise download again. The caller holds the
// lock, and calls remove when done.
func (p *preparation) stage(jar string) (staged *preparation, remove func(), err error) {
	p.removeOldStages()
	dir, err := os.MkdirTemp(p.q.Dir, stagePrefix+"*")
	if err != nil {
		return nil, nil, prepareIOError(err, "cannot create a folder for the installer")
	}
	remove = func() { _ = os.RemoveAll(dir) }
	query := *p.q
	query.Dir = dir
	staged = &preparation{q: &query, loader: p.loader, client: p.client, spec: p.spec, progress: p.progress}
	// The file without which the installer refuses a folder.
	if err := staged.writeFile("launcher_profiles.json", []byte(`{"profiles":{}}`+"\n")); err != nil {
		remove()
		return nil, nil, err
	}
	needed := []string{p.versionPath(p.q.Minecraft, ".json"), p.versionPath(p.q.Minecraft, ".jar")}
	for _, l := range installerLibraries(jar, p.q.System) {
		source, err := p.join(l.file.Path)
		if err == nil && l.file.SHA1 != "" && fileMatches(source, l.file.Size, l.file.SHA1) {
			needed = append(needed, l.file.Path)
		}
	}
	for _, rel := range needed {
		if err := p.copyTo(staged, rel); err != nil {
			remove()
			return nil, nil, err
		}
	}
	return staged, remove, nil
}

// removeOldStages removes what a packdex that was killed left behind.
func (p *preparation) removeOldStages() {
	entries, err := os.ReadDir(p.q.Dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), stagePrefix) {
			_ = os.RemoveAll(filepath.Join(p.q.Dir, entry.Name()))
		}
	}
}

// installerLibraries lists the libraries that the installer checks or downloads.
// It only saves downloads, so a jar that cannot be read has none.
func installerLibraries(jar string, on System) []library {
	archive, err := zip.OpenReader(jar)
	if err != nil {
		return nil
	}
	defer func() { _ = archive.Close() }()
	var out []library
	for _, name := range []string{"install_profile.json", "version.json"} {
		f, err := archive.Open(name)
		if err != nil {
			continue
		}
		var data struct {
			Libraries []libraryJSON `json:"libraries"`
		}
		err = json.NewDecoder(io.LimitReader(f, prepareDataLimit)).Decode(&data)
		_ = f.Close()
		if err != nil {
			continue
		}
		if found, err := libraries(data.Libraries, on); err == nil {
			out = append(out, found...)
		}
	}
	return out
}

// copyTo copies a file into another folder. It is never a link: the installer
// would write through it.
func (p *preparation) copyTo(other *preparation, rel string) error {
	source, err := p.join(rel)
	if err != nil {
		return err
	}
	target, err := other.join(rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), prepareDirMode); err != nil {
		return prepareIOError(err, "cannot create a folder for "+rel)
	}
	return copyFile(source, target)
}

// adopt moves the files of the note from the staging folder into the shared one,
// each in one go. A file that another installation made and that is unchanged
// stays, since a build of the same name may differ in its bytes; the returned
// note has the files as they are then.
func (p *preparation) adopt(staged *preparation, note loaderNote) (loaderNote, error) {
	none := loaderNote{Format: noteFormat, Files: nil}
	others := p.otherNotes()
	out := loaderNote{Format: noteFormat, Files: make([]noteFile, 0, len(note.Files))}
	for _, f := range note.Files {
		source, err := staged.join(f.Path)
		if err != nil {
			return none, err
		}
		target, err := p.join(f.Path)
		if err != nil {
			return none, err
		}
		size, sum, err := hashFile(target)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return none, prepareIOError(err, "cannot read "+f.Path)
		}
		there := noteFile{Path: f.Path, Size: size, SHA1: sum}
		if err == nil && (there == f || others[there]) {
			out.Files = append(out.Files, there)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), prepareDirMode); err != nil {
			return none, prepareIOError(err, "cannot create a folder for "+f.Path)
		}
		if err := os.Rename(source, target); err != nil {
			return none, prepareIOError(err, "cannot write "+f.Path)
		}
		out.Files = append(out.Files, f)
	}
	return out, nil
}

// otherNotes are the files that the installations of other versions made.
func (p *preparation) otherNotes() map[noteFile]bool {
	files := map[noteFile]bool{}
	entries, err := os.ReadDir(filepath.Join(p.q.Dir, "ready"))
	if err != nil {
		return files
	}
	for _, entry := range entries {
		rel := path.Join("ready", entry.Name())
		if !strings.HasSuffix(rel, noteSuffix) || rel == p.notePath() || model.CheckRelPath(rel) != nil {
			continue
		}
		var note loaderNote
		body, err := p.readFile(rel)
		if err != nil || json.Unmarshal(body, &note) != nil || note.Format != noteFormat {
			continue
		}
		for _, f := range note.Files {
			files[f] = true
		}
	}
	return files
}
