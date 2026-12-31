package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/loader"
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
	Loader        string // "" is loader.Default
	LoaderVersion string // "" picks the newest loader release for Minecraft
}

// InitResult says what init made.
type InitResult struct {
	Dir           string `json:"dir"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	Minecraft     string `json:"minecraft"`
	Loader        string `json:"loader"`
	LoaderVersion string `json:"loader_version"`
	// LoaderNotice is set when the loader version came from the built-in
	// table instead of the maven, and may be older than the latest.
	LoaderNotice string `json:"loader_notice,omitempty"`
}

// DefaultPackVersion is the version of a new pack.
const DefaultPackVersion = "0.1.0"

// Init creates an empty pack. It never overwrites one.
func (d *Deps) Init(ctx context.Context, q InitRequest) (InitResult, error) {
	var res InitResult
	if q.Name == "" {
		q.Name = filepath.Base(q.Dir)
	}
	if q.Version == "" {
		q.Version = DefaultPackVersion
	}
	if q.Loader == "" {
		q.Loader = loader.Default
	}
	if !loader.Valid(q.Loader) {
		return res, usage(fmt.Sprintf("unsupported loader %q", q.Loader), "Use "+loader.Names())
	}
	if q.Minecraft == "" {
		return res, usage("--minecraft is needed", "For example --minecraft 1.21.1; the newest "+loader.Display(q.Loader)+" for it is picked")
	}
	if err := model.CheckMinecraft(q.Minecraft); err != nil {
		var bad *model.Error
		if errors.As(err, &bad) {
			return res, usage(bad.Message, bad.Hint)
		}
		return res, err
	}
	chosen, notice, err := d.initLoader(ctx, q.Loader, q.Minecraft, q.LoaderVersion)
	if err != nil {
		return res, err
	}
	res.LoaderNotice = notice
	for _, name := range []string{manifest.Filename, lock.Filename} {
		if _, err := os.Lstat(filepath.Join(q.Dir, name)); !errors.Is(err, fs.ErrNotExist) {
			return res, usage(q.Dir+" already holds "+name, "Choose another folder")
		}
	}
	packLoader := chosen
	src, err := manifest.Render(&manifest.Manifest{
		Format: manifest.Format, Name: q.Name, Version: q.Version, Summary: "", Authors: nil, License: "",
		Minecraft: q.Minecraft, AcceptMinecraft: nil, Loader: packLoader, ServerModsOnClient: false, Targets: nil, Prefer: nil, Java: model.Java{},
		Mods: nil, ResourcePacks: nil, Shaders: nil,
	})
	if err != nil {
		return res, err
	}
	data, err := lock.Encode(&lock.Lock{Minecraft: q.Minecraft, Loader: packLoader, Entries: map[string]lock.Entry{}})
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
	res.Dir, res.Name, res.Version, res.Minecraft = q.Dir, q.Name, q.Version, q.Minecraft
	res.Loader, res.LoaderVersion = chosen.Name, chosen.Version
	return res, nil
}

// initLoader resolves the version of a pack's loader. An explicit
// version is validated and stands; an empty one is the maven's newest
// release for the line, or the built-in table with a notice.
func (d *Deps) initLoader(ctx context.Context, name, minecraft, version string) (model.Loader, string, error) {
	l, err := loader.Get(name)
	if err != nil {
		return model.Loader{}, "", err
	}
	if version != "" {
		if err := loader.CheckLine(name, minecraft, version); err != nil {
			var bad *model.Error
			if !errors.As(err, &bad) {
				return model.Loader{}, "", err
			}
			return model.Loader{}, "", &model.Error{
				Code: model.CodeUsage, Message: bad.Message, Hint: bad.Hint, Entries: nil, Err: err,
			}
		}
		return model.Loader{Name: name, Version: version}, "", nil
	}
	if d.Loader != nil {
		latest, err := d.Loader.Latest(ctx, name, minecraft)
		switch {
		case ctx.Err() != nil:
			return model.Loader{}, "", fmt.Errorf("looking up %s: %w", l.Display(), ctx.Err())
		case err == nil:
			return model.Loader{Name: name, Version: latest}, "", nil
		case model.CodeOf(err) == model.CodeNoVersion:
			return model.Loader{}, "", err // the maven's answer is the most specific
		}
	}
	fallback, ok := l.Fallback(minecraft)
	if !ok {
		return model.Loader{}, "", &model.Error{
			Code:    model.CodeNoVersion,
			Message: "no known " + l.Display() + " release for Minecraft " + minecraft,
			Hint:    "Check --minecraft, or pass --loader-version",
			Entries: nil, Err: nil,
		}
	}
	return model.Loader{Name: name, Version: fallback},
		"could not read the " + l.Display() + " version list; using the built-in " + l.Display() + " " + fallback + ", which may be older than the latest", nil
}

// ignored is what stays out of a pack's Git repository. packdex reads no .env
// file, but people keep API keys in them.
var ignored = []string{"run/", "dist/", SiteFolder + "/", ".packdex/", ".env", ".env.*"}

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
