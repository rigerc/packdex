package install

import (
	"crypto/sha512"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"github.com/rigerc/packdex/internal/gameopts"
	"github.com/rigerc/packdex/internal/model"
)

func isOptions(p string) bool { return model.FoldPath(p) == model.FoldPath(gameopts.Filename) }

func hashOf(data []byte) string {
	sum := sha512.Sum512(data)
	return hex.EncodeToString(sum[:])
}

// planOptions gives the client's options.txt its own rules (SPEC section 4.3).
// The game rewrites that file all the time, so the user's version is never "not
// edited", and a .new file next to it would help nobody.
func planOptions(game string, want Wanted, actions []Action) error {
	for i := range actions {
		a := &actions[i]
		n, wanted := want.Files[a.Path]
		if !wanted || !isOptions(a.Path) || n.From.File == "" || n.Size > gameopts.MaxSize {
			continue
		}
		if a.Op == OpLeave && a.Disk == nil {
			a.Op = OpWrite // removing it is how a player starts over
		}
		switch a.Op {
		case OpWrite, OpReplace, OpBackup, OpKeep:
		default:
			continue
		}
		pack, err := os.ReadFile(n.Local)
		if err != nil {
			return ioFail(err, "cannot read %s", n.From.File)
		}
		if a.Op != OpKeep {
			a.NoVersion = gameopts.NoVersion(pack)
			continue
		}
		if a.Disk.Size > gameopts.MaxSize {
			continue
		}
		player, err := os.ReadFile(filepath.Join(game, filepath.FromSlash(a.Disk.Name))) //nolint:gosec // a path ScanDisk checked
		if err != nil {
			return ioFail(err, "cannot read %s", a.Disk.Name)
		}
		if hashOf(player) != a.Disk.SHA512 {
			return fail(model.CodeConflict, "Close the game and run the command again", nil, "%s changed while installing", a.Disk.Name)
		}
		a.Op, a.NewPath, a.NewDisk, a.NewDone = OpLeave, "", nil, false
		if merged := gameopts.Merge(player, pack); len(merged) > len(player) {
			a.Op, a.Content = OpMerge, merged
		}
	}
	return nil
}

// compareOptions lists options.txt when the options that the pack would take from
// it differ from what the pack has.
func (c *capturer) compareOptions(rel, full string, known bool) error {
	game, err := readOptions(full)
	if err != nil {
		return ioFail(err, "cannot read %s", rel)
	}
	fold := model.FoldPath(rel)
	if known && c.installed[fold].SHA512 == hashOf(game) && len(c.opts.Options) == 0 {
		return nil
	}
	f := Captured{Path: rel, Status: CaptureNew, Dest: "files/client/" + gameopts.Filename}
	var pack []byte
	if in, ok := c.pack[fold]; ok {
		f.Status, f.Dest = CaptureChanged, in.from
		if pack, err = readOptions(in.local); err != nil {
			return ioFail(err, "cannot read %s", in.from)
		}
	}
	got, err := gameopts.Capture(game, pack, c.opts.Options)
	if err != nil {
		return fail(model.CodeUsage, "Use a key or a glob, such as 'key_*'", err, "a pattern for options.txt is not valid")
	}
	if len(got.Unmatched) > 0 {
		return fail(model.CodeNotFound, "Settings of this computer or player are never captured; start the game once to get the keys of new mods", nil,
			"%s has no setting for the pack that matches %s", rel, strings.Join(got.Unmatched, ", "))
	}
	if got.Changed {
		c.found[rel], c.content[rel] = f, got.Content
	}
	return nil
}

// readOptions never returns nil for a file that exists, also when it is empty.
func readOptions(full string) ([]byte, error) {
	info, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	if info.Size() > gameopts.MaxSize {
		return nil, fail(model.CodeConflict, "", nil, "%s is too large for an options file", filepath.Base(full))
	}
	data, err := os.ReadFile(full) //nolint:gosec // a checked path of the game folder or the pack
	if data == nil {
		data = []byte{}
	}
	return data, err
}
