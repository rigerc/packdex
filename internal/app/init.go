package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// InitRequest describes a new pack. Dir is absolute.
type InitRequest struct {
	Dir           string
	Name          string // default: the folder name
	Version       string // default 0.1.0
	Minecraft     string
	LoaderVersion string
}

// InitResult says what init made.
type InitResult struct {
	Dir           string `json:"dir"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	Minecraft     string `json:"minecraft"`
	LoaderVersion string `json:"loader_version"`
}

// DefaultPackVersion is the version of a new pack.
const DefaultPackVersion = "0.1.0"

// Init creates an empty pack. It never overwrites one.
func (d *Deps) Init(q InitRequest) (InitResult, error) {
	var res InitResult
	if q.Name == "" {
		q.Name = filepath.Base(q.Dir)
	}
	if q.Version == "" {
		q.Version = DefaultPackVersion
	}
	if q.Minecraft == "" || q.LoaderVersion == "" {
		return res, usage("--minecraft and --loader-version are needed", "For example --minecraft 1.21.1 --loader-version 21.1.200")
	}
	for _, name := range []string{manifest.Filename, lock.Filename} {
		if _, err := os.Lstat(filepath.Join(q.Dir, name)); !errors.Is(err, fs.ErrNotExist) {
			return res, usage(q.Dir+" already holds "+name, "Choose another folder")
		}
	}
	loader := model.Loader{Name: model.LoaderNeoForge, Version: q.LoaderVersion}
	src, err := manifest.Render(&manifest.Manifest{
		Format: manifest.Format, Name: q.Name, Version: q.Version, Summary: "", Authors: nil, License: "",
		Minecraft: q.Minecraft, Loader: loader, Targets: nil, Prefer: nil,
		Mods: nil, ResourcePacks: nil, Shaders: nil,
	})
	if err != nil {
		return res, err
	}
	data, err := lock.Encode(&lock.Lock{Minecraft: q.Minecraft, Loader: loader, Entries: map[string]lock.Entry{}})
	if err != nil {
		return res, err
	}
	if err := scaffold(q.Dir); err != nil {
		return res, err
	}
	// The manifest goes last: it is what makes the folder a pack.
	for _, f := range []struct {
		name string
		data []byte
	}{{lock.Filename, data}, {manifest.Filename, src}} {
		if err := createFile(filepath.Join(q.Dir, f.name), f.data); err != nil {
			return res, err
		}
	}
	return InitResult(q), nil
}

// ignored are the folders of a pack that stay out of Git.
var ignored = []string{"run/", "dist/", ".packdex/"}

// scaffold adds the folders and ignore lines of a pack folder to dir.
func scaffold(dir string) error {
	for _, sub := range []string{"files/common", "files/client", "files/server", "jars"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(sub)), 0o750); err != nil {
			return ioError("cannot create "+sub, err)
		}
	}
	path := filepath.Join(dir, ".gitignore")
	old, err := os.ReadFile(path) // #nosec G304 -- inside the chosen pack folder
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ioError("cannot read .gitignore", err)
	}
	have := strings.Split(strings.ReplaceAll(string(old), "\r\n", "\n"), "\n")
	out := string(old)
	for _, line := range ignored {
		if slices.Contains(have, line) || slices.Contains(have, "/"+line) {
			continue
		}
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += line + "\n"
	}
	if out == string(old) {
		return nil
	}
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil { //nolint:gosec // shared through Git
		return ioError("cannot write .gitignore", err)
	}
	return nil
}

func createFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // shared through Git
	if err != nil {
		return ioError("cannot create "+filepath.Base(path), err)
	}
	_, werr := f.Write(data)
	if err := errors.Join(werr, f.Close()); err != nil {
		return ioError("cannot write "+filepath.Base(path), err)
	}
	return nil
}

func ioError(message string, err error) error {
	return &model.Error{Code: model.CodeInternal, Message: message, Hint: "", Entries: nil, Err: err}
}

// absFrom resolves p against the working folder.
func absFrom(workDir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(workDir, p)
}
