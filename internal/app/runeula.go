package app

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/server"
)

const eulaName = "eula.txt"

// eulaMark makes an accepted eula.txt differ from one that the pack ships.
const eulaMark = "# accepted by you through packdex\n"

// acceptedEULA fails unless the user has accepted Minecraft's EULA: with the
// flag, their config, the eula.txt of the server folder, or when asked. A check
// folder is emptied, so its eula.txt does not count.
func (d *Deps) acceptedEULA(ctx context.Context, q RunServerRequest, packDir, dir string, env []string) error {
	if q.AcceptEULA || d.Config.AcceptEULA {
		return nil
	}
	if !q.Check {
		ok, err := usersEULA(packDir, dir, env)
		if ok || err != nil {
			return err
		}
	}
	if q.Confirm != nil {
		ok, err := q.Confirm(ctx, server.EULAURL)
		if ok || err != nil {
			return err
		}
	}
	return &model.Error{
		Code: model.CodeEULA, Message: "Minecraft's EULA is not accepted: " + server.EULAURL,
		Hint:    "Give --accept-eula, run packdex config set accept_eula true, or set eula=true in " + filepath.Join(dir, eulaName) + " yourself",
		Entries: nil, Err: nil,
	}
}

// writeEULA records the acceptance in the folder, after the install.
func writeEULA(packDir, dir string, env []string) error {
	ok, err := usersEULA(packDir, dir, env)
	if ok || err != nil {
		return err
	}
	if err := server.AcceptEULA(dir); err != nil {
		return err
	}
	shipped, err := packEULA(packDir, dir)
	if err != nil || !shipped {
		return err
	}
	path := filepath.Join(dir, eulaName)
	data, err := os.ReadFile(path) // #nosec G304 -- the server folder
	if err == nil {
		err = os.WriteFile(path, append(data, "\n"+eulaMark...), 0o644) // #nosec G306 G703 -- as above; not a secret
	}
	if err != nil {
		return ioError("cannot write "+path, err)
	}
	return nil
}

// usersEULA reports whether dir holds an eula.txt that accepts the EULA and is
// not the pack's: a pack cannot accept it for the user.
func usersEULA(packDir, dir string, env []string) (bool, error) {
	path := filepath.Join(dir, eulaName)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, ioError("cannot inspect "+path, err)
	}
	// Writing through a link would change a file of the pack's choosing.
	if !info.Mode().IsRegular() {
		return false, &model.Error{
			Code: model.CodeUnsafePath, Message: path + " is not a normal file", Hint: "Delete it", Entries: nil, Err: nil,
		}
	}
	accepted, err := server.EULAAccepted(dir)
	if err != nil || !accepted {
		return false, err
	}
	shipped, err := packEULA(packDir, dir)
	if err != nil || shipped {
		return false, err
	}
	// A clone brings a committed run/server/eula.txt along. Without an answer
	// from Git the file does not count either.
	tracked, err := install.GitTracks(packDir, path, env)
	return err == nil && !tracked, nil
}

// packEULA reports whether eula.txt in dir is a file of the pack: installed from
// files/ and unchanged, or the same as one the pack has now.
func packEULA(packDir, dir string) (bool, error) {
	sum, err := sha512Of(filepath.Join(dir, eulaName))
	if err != nil {
		return false, err
	}
	state, _, err := install.ReadState(dir)
	if err != nil {
		return false, err
	}
	for name, file := range state.Files {
		if strings.EqualFold(name, eulaName) && file.From.File != "" && file.SHA512 == sum {
			return true, nil
		}
	}
	for _, side := range []string{"common", "server"} {
		folder := filepath.Join(packDir, "files", side)
		entries, err := os.ReadDir(folder)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, ioError("cannot read "+folder, err)
		}
		for _, e := range entries {
			if !strings.EqualFold(e.Name(), eulaName) || !e.Type().IsRegular() {
				continue
			}
			other, err := sha512Of(filepath.Join(folder, e.Name()))
			if err != nil || other == sum {
				return err == nil, err
			}
		}
	}
	return false, nil
}

func sha512Of(path string) (string, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- eula.txt of the server folder or the pack
	if err != nil {
		return "", ioError("cannot read "+path, err)
	}
	sum := sha512.Sum512(data)
	return hex.EncodeToString(sum[:]), nil
}
