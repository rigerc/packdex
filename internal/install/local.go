package install

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/pelletier/go-toml/v2"

	"github.com/rigerc/packdex/internal/model"
)

const (
	localName   = "local.toml"
	localFormat = 1
)

// Local is <pack>/.packdex/local.toml: the game folders of this computer.
type Local struct {
	Format   int       `toml:"format"`
	Client   string    `toml:"client,omitempty"`
	Server   string    `toml:"server,omitempty"`
	Launcher *Launcher `toml:"launcher,omitempty"`
	// Java holds the settings that win over the pack's on this computer; nil is
	// none.
	Java *model.Java `toml:"-"`
}

// localFile is Local as it is written.
type localFile struct {
	Local
	Java *model.JavaTables `toml:"java,omitempty"`
}

// Launcher is the [launcher] table: the instance `packdex play` uses on this
// computer. Managed is true when packdex created the instance.
type Launcher struct {
	Name     string `toml:"name"`
	Instance string `toml:"instance"`
	Managed  bool   `toml:"managed,omitempty"`
	// Estimated means that the memory in Java is packdex's estimate. No file sets
	// it, so play neither updates it nor switches it off.
	Estimated bool `toml:"estimated,omitempty"`
	// Java is what packdex last wrote into the instance's Java settings; nil is
	// nothing. A field that differs in the instance was changed by the user.
	Java *model.JavaTable `toml:"java,omitempty"`
}

// GetJava returns the settings packdex last wrote into the instance.
func (l Launcher) GetJava() model.JavaSettings {
	settings, _, err := javaRecord(l.Java)
	if err != nil {
		return model.JavaSettings{} // ReadLocal has refused it already
	}
	return settings
}

// WithJava returns l with that record replaced.
func (l Launcher) WithJava(s model.JavaSettings) Launcher {
	l.Java = nil
	if !s.IsZero() {
		table := s.Table()
		l.Java = &table
	}
	return l
}

// javaRecord reads the record field by field: the fields can be from different
// times, so min_memory may be more than memory. On failure it also names the
// wrong field.
func javaRecord(t *model.JavaTable) (model.JavaSettings, string, error) {
	var out model.JavaSettings
	if t == nil {
		return out, "", nil
	}
	for _, one := range []model.JavaTable{
		{Memory: t.Memory, MinMemory: nil, Flags: nil},
		{Memory: nil, MinMemory: t.MinMemory, Flags: nil},
		{Memory: nil, MinMemory: nil, Flags: t.Flags},
	} {
		s, field, err := one.Settings()
		if err != nil {
			return out, field, err
		}
		out.Memory += s.Memory
		out.MinMemory += s.MinMemory
		if s.Flags != nil {
			out.Flags = s.Flags
		}
	}
	return out, "", nil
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

// GetJava returns the Java settings of a side as local.toml sets them.
func (l Local) GetJava(side model.Side) model.JavaSettings {
	if l.Java == nil {
		return model.JavaSettings{}
	}
	return l.Java.Get(side)
}

// SetJava returns l with the Java settings of a side replaced.
func (l Local) SetJava(side model.Side, s model.JavaSettings) Local {
	java := model.Java{}.Set(model.SideClient, l.GetJava(model.SideClient)).Set(model.SideServer, l.GetJava(model.SideServer))
	java = java.Set(side, s)
	l.Java = &java
	if java.Client.IsZero() && java.Server.IsZero() {
		l.Java = nil
	}
	return l
}

// ReadLocal reads the file strictly. A missing file is the zero value. A file
// that Git tracks, or that is reached through a link, is refused: a cloned pack
// could otherwise choose the folder packdex writes to (SPEC section 7.1).
func ReadLocal(packDir string) (Local, error) {
	return readLocal(packDir, GitOptions{URL: "", Ref: "", Git: "", Env: nil})
}

// readLocal is ReadLocal with the git executable and environment to use.
func readLocal(packDir string, git GitOptions) (Local, error) {
	var l Local
	path := filepath.Join(packDir, metaDir, localName)
	info, err := lstatLocal(packDir)
	if err != nil || info == nil {
		return l, err
	}
	if err := refuseTracked(packDir, info, git); err != nil {
		return l, err
	}
	data, err := os.ReadFile(path) //nolint:gosec // inside the pack folder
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
	var file localFile
	if err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&file); err != nil {
		return bad(err, "has unknown or wrong fields")
	}
	l = file.Local
	if l.Format != localFormat {
		return bad(nil, "needs format = 1")
	}
	for _, dir := range []string{l.Client, l.Server} {
		if dir != "" && !filepath.IsAbs(dir) {
			return bad(nil, "has a relative game folder")
		}
	}
	if l.Launcher != nil {
		if err := checkLauncher(*l.Launcher); err != nil {
			return bad(err, err.Error())
		}
		if _, field, err := javaRecord(l.Launcher.Java); err != nil {
			return Local{}, javaFailure(err, fmt.Sprintf("%s: launcher.java.%s", path, field))
		}
	}
	return readJava(path, l, file.Java)
}

// readJava adds the [java] tables to l.
func readJava(path string, l Local, tables *model.JavaTables) (Local, error) {
	if tables == nil {
		return l, nil
	}
	for _, t := range []struct {
		side  model.Side
		table *model.JavaTable
	}{{model.SideClient, tables.Client}, {model.SideServer, tables.Server}} {
		if t.table == nil {
			continue
		}
		settings, field, err := t.table.Settings()
		if err != nil {
			return Local{}, javaFailure(err, fmt.Sprintf("%s: java.%s.%s", path, t.side, field))
		}
		l = l.SetJava(t.side, settings)
	}
	return l, nil
}

// javaFailure turns a refused setting into an error about local.toml.
func javaFailure(err error, where string) error {
	hint := ""
	var why *model.Error
	if errors.As(err, &why) {
		hint = why.Hint
	}
	return fail(model.CodeManifestInvalid, hint, nil, "%s: %s", where, err.Error())
}

func checkLauncher(l Launcher) error {
	if !slices.Contains(model.LauncherNames(), model.LauncherName(l.Name)) {
		return fmt.Errorf("has an unknown launcher %q", l.Name)
	}
	if l.Instance == "" {
		return errors.New("has no launcher instance")
	}
	if err := model.CheckFilename(l.Instance); err != nil {
		return fmt.Errorf("has an unsafe launcher instance name: %v", err)
	}
	return nil
}

// WriteLocal replaces the file, creating .packdex when needed.
func WriteLocal(packDir string, l Local) error {
	if l.Launcher != nil {
		if err := checkLauncher(*l.Launcher); err != nil {
			return fail(model.CodeManifestInvalid, "Fix the launcher link", err, "local.toml %s", err.Error())
		}
		if _, field, err := javaRecord(l.Launcher.Java); err != nil {
			return javaFailure(err, "local.toml: launcher.java."+field)
		}
	}
	l.Format = localFormat
	file := localFile{Local: l, Java: nil}
	if l.Java != nil {
		tables := model.JavaTables{Client: nil, Server: nil}
		for _, t := range []struct {
			side model.Side
			to   **model.JavaTable
		}{{model.SideClient, &tables.Client}, {model.SideServer, &tables.Server}} {
			settings := l.Java.Get(t.side)
			if settings.IsZero() {
				continue
			}
			if err := settings.Check(); err != nil {
				return javaFailure(err, fmt.Sprintf("local.toml: java.%s", t.side))
			}
			table := settings.Table()
			*t.to, file.Java = &table, &tables
		}
	}
	data, err := toml.Marshal(file)
	if err != nil {
		return fail(model.CodeInternal, "", err, "cannot encode local.toml")
	}
	// Writing through a link would replace a file the pack chose.
	if _, err := lstatLocal(packDir); err != nil {
		return err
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
