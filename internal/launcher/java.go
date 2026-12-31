package launcher

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rigerc/packdex/internal/model"
)

// Heap sizes in MB that Pandora and cmd-launcher give an instance by default.
// Prism has the same minimum.
const (
	DefaultMinMemory = 512
	DefaultMaxMemory = 4096
)

// JavaState is what an instance sets for Java itself. An override that is
// switched off counts as not set.
type JavaState struct {
	Settings model.JavaSettings
	// Maximum is the heap in MB that the game gets, also when it is the launcher's
	// own default. 0 is unknown.
	Maximum int
	// Default marks set fields that hold the launcher's own default, so nobody
	// needs to have chosen them.
	Default JavaDefaults
	// Shared means that memory and min_memory have one switch, and it is on: a
	// default can then stand next to a chosen value.
	Shared bool
}

// JavaDefaults marks fields of JavaState.
type JavaDefaults struct{ Memory, MinMemory, Flags bool }

// FillMemory gives a memory size that is unset the launcher's default, moved so
// that the minimum is not above the maximum.
func FillMemory(s model.JavaSettings) model.JavaSettings {
	if s.Memory == 0 {
		s.Memory = max(DefaultMaxMemory, s.MinMemory)
	}
	if s.MinMemory == 0 {
		s.MinMemory = min(DefaultMinMemory, s.Memory)
	}
	return s
}

// MemoryDefaults reports which sizes FillMemory would have chosen.
func MemoryDefaults(s model.JavaSettings) JavaDefaults {
	return JavaDefaults{
		Memory:    s.Memory != 0 && s.Memory == max(DefaultMaxMemory, s.MinMemory),
		MinMemory: s.MinMemory != 0 && s.Memory != 0 && s.MinMemory == min(DefaultMinMemory, s.Memory),
		Flags:     false,
	}
}

// ReadSettings reads a settings file of an instance and its mode. Anything but a
// regular file is refused, since ReplaceSettings would replace a link. A missing
// file is fs.ErrNotExist.
func ReadSettings(path string) ([]byte, fs.FileMode, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, err
	}
	if err != nil {
		return nil, 0, settingsError("read", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, &model.Error{
			Code: model.CodeUnsafePath, Message: path + " is not a regular file",
			Hint: "Replace it with a normal file", Entries: nil, Err: nil,
		}
	}
	data, err := os.ReadFile(path) //nolint:gosec // the instance file just inspected
	if err != nil {
		return nil, 0, settingsError("read", path, err)
	}
	return data, info.Mode().Perm(), nil
}

// ReplaceSettings writes a settings file of an instance in one step.
func ReplaceSettings(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return settingsError("write", path, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // already gone after rename
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Sync(), tmp.Close()); err != nil {
		return settingsError("write", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return settingsError("write", path, err)
	}
	return nil
}

func settingsError(verb, path string, err error) error {
	return &model.Error{
		Code: model.CodeInternal, Message: fmt.Sprintf("cannot %s %s", verb, path),
		Hint: "Check the folder's permissions and free space", Entries: nil, Err: err,
	}
}
