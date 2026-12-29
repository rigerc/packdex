package server

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/magiconair/properties"

	"github.com/rigerc/packdex/internal/model"
)

const (
	eulaFile  = "eula.txt"
	eulaLimit = 64 << 10
	eulaText  = "# Accepted with packdex: " + EULAURL + "\neula=true\n"
)

// EULAAccepted reports whether eula.txt in dir accepts Minecraft's EULA. A file
// that is missing or cannot be parsed does not.
func EULAAccepted(dir string) (bool, error) {
	name := filepath.Join(dir, eulaFile)
	info, err := os.Stat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, eulaError("cannot read "+name, err)
	}
	// Opening a pipe or a device could block for ever.
	if !info.Mode().IsRegular() {
		return false, eulaError(name+" is not a regular file", nil)
	}
	f, err := os.Open(name) // #nosec G304 -- eula.txt of the server folder
	if err != nil {
		return false, eulaError("cannot read "+name, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, eulaLimit))
	if err != nil {
		return false, eulaError("cannot read "+name, err)
	}
	// Minecraft loads the file as ISO 8859-1 and knows nothing of ${} references.
	loader := properties.Loader{Encoding: properties.ISO_8859_1, DisableExpansion: true, IgnoreMissing: false}
	parsed, err := loader.LoadBytes(data)
	if err != nil {
		// Minecraft cannot read it either, so nothing has been accepted.
		return false, nil //nolint:nilerr // an unreadable answer is "no"
	}
	value, _ := parsed.Get("eula")
	return strings.EqualFold(value, "true"), nil
}

// AcceptEULA records in dir that the user accepted it.
func AcceptEULA(dir string) error {
	name := filepath.Join(dir, eulaFile)
	info, err := os.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return eulaError("cannot read "+name, err)
	case !info.Mode().IsRegular():
		return &model.Error{
			Code: model.CodeUnsafePath, Message: name + " is a link or not a regular file",
			Hint: "Remove it and try again", Entries: nil, Err: nil,
		}
	}
	tmp, err := os.CreateTemp(dir, ".eula-*.tmp")
	if err != nil {
		return eulaError("cannot write "+name, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // fails once renamed
	_, err = tmp.WriteString(eulaText)
	// CreateTemp makes it private; the server may run as another user.
	err = errors.Join(err, tmp.Chmod(0o644), tmp.Sync(), tmp.Close())
	if err == nil {
		// Renaming replaces a link that appeared meanwhile instead of following it.
		err = os.Rename(tmp.Name(), name)
	}
	if err != nil {
		return eulaError("cannot write "+name, err)
	}
	return nil
}

func eulaError(message string, err error) error {
	return &model.Error{Code: model.CodeInternal, Message: message, Hint: "Check the server folder", Entries: nil, Err: err}
}
