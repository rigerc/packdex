package install

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"

	"github.com/rigerc/packdex/internal/model"
)

const (
	localName   = "local.toml"
	localFormat = 1
)

// Local is <pack>/.packdex/local.toml: the game folders of this computer.
type Local struct {
	Format int    `toml:"format"`
	Client string `toml:"client,omitempty"`
	Server string `toml:"server,omitempty"`
}

// Get returns the remembered folder of a side, or "".
func (l Local) Get(side model.Side) string {
	if side == model.SideServer {
		return l.Server
	}
	return l.Client
}

// Set returns l with the folder of a side replaced.
func (l Local) Set(side model.Side, dir string) Local {
	if side == model.SideServer {
		l.Server = dir
	} else {
		l.Client = dir
	}
	return l
}

// ReadLocal reads the file strictly. A missing file is the zero value.
func ReadLocal(packDir string) (Local, error) {
	var l Local
	path := filepath.Join(packDir, metaDir, localName)
	data, err := os.ReadFile(path) //nolint:gosec // inside the pack folder
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, ioFail(err, "cannot read %s", path)
	}
	bad := func(cause error, why string) (Local, error) {
		return Local{}, fail(model.CodeManifestInvalid, "Fix or delete the file", cause, "%s %s", path, why)
	}
	var head struct {
		Format int `toml:"format"`
	}
	if err := toml.Unmarshal(data, &head); err != nil {
		return bad(err, "is not valid TOML")
	}
	if head.Format > localFormat {
		return Local{}, fail(model.CodeFormatTooNew, "Upgrade packdex", nil, "%s has a newer format", path)
	}
	if err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&l); err != nil {
		return bad(err, "has unknown or wrong fields")
	}
	if l.Format != localFormat {
		return bad(nil, "needs format = 1")
	}
	for _, dir := range []string{l.Client, l.Server} {
		if dir != "" && !filepath.IsAbs(dir) {
			return bad(nil, "has a relative game folder")
		}
	}
	return l, nil
}

// WriteLocal replaces the file, creating .packdex when needed.
func WriteLocal(packDir string, l Local) error {
	l.Format = localFormat
	data, err := toml.Marshal(l)
	if err != nil {
		return fail(model.CodeInternal, "", err, "cannot encode local.toml")
	}
	dir := filepath.Join(packDir, metaDir)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return ioFail(err, "cannot create %s", dir)
	}
	if err := writeAtomic(filepath.Join(dir, localName), data, fileMode); err != nil {
		return ioFail(err, "cannot write local.toml")
	}
	return nil
}
