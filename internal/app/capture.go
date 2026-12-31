package app

import (
	"path/filepath"
	"slices"

	"github.com/rigerc/packdex/internal/gameopts"
	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/model"
)

// CaptureRequest selects what to copy back into the pack.
type CaptureRequest struct {
	WorkDir string
	Side    model.Side // "" is client
	Paths   []string   // game folder paths; none only lists
	Options []string   // globs over the keys of options.txt; implies its path
}

// CapturedFile is a game file that differs from the pack.
type CapturedFile struct {
	Path   string                `json:"path"`
	Status install.CaptureStatus `json:"status"`
	Dest   string                `json:"dest"`
}

// CaptureResult lists the differences and whether they were copied.
type CaptureResult struct {
	GameDir string         `json:"game_dir"`
	Copied  bool           `json:"copied"`
	Files   []CapturedFile `json:"files"`
}

// Capture brings files changed in the game folder back into files/.
func (d *Deps) Capture(q CaptureRequest) (CaptureResult, error) {
	res := CaptureResult{GameDir: "", Copied: false, Files: []CapturedFile{}}
	if q.Side == "" {
		q.Side = model.SideClient
	}
	if q.Side != model.SideClient && q.Side != model.SideServer {
		return res, usage("--side must be client or server", "")
	}
	if len(q.Options) > 0 {
		if q.Side != model.SideClient {
			return res, usage("--option is for the client", "A server has no options.txt")
		}
		for _, pattern := range q.Options {
			if gameopts.CheckPattern(pattern) != nil {
				return res, usage("--option "+pattern+" is not a valid pattern", "Use a key or a glob, such as 'key_*'")
			}
		}
		if !slices.Contains(q.Paths, gameopts.Filename) {
			q.Paths = append(slices.Clone(q.Paths), gameopts.Filename)
		}
	}
	root, err := d.findPack(q.WorkDir)
	if err != nil {
		return res, err
	}
	local, err := install.ReadLocal(root)
	if err != nil {
		return res, err
	}
	res.GameDir = local.Get(q.Side)
	if res.GameDir == "" {
		res.GameDir = filepath.Join(root, "run", string(q.Side))
	}
	state, found, err := install.ReadState(res.GameDir)
	if err != nil {
		return res, err
	}
	if !found || state.Side != q.Side {
		return res, &model.Error{
			Code:    model.CodeStateInvalid,
			Message: res.GameDir + " has no " + string(q.Side) + " install",
			Hint:    "Run packdex install --side " + string(q.Side),
			Entries: nil, Err: nil,
		}
	}
	done, err := install.Capture(install.CaptureOptions{GameDir: res.GameDir, PackDir: root, State: state, Paths: q.Paths, Options: q.Options})
	if err != nil {
		return res, err
	}
	res.Copied = done.Copied
	for _, f := range done.Files {
		res.Files = append(res.Files, CapturedFile{Path: f.Path, Status: f.Status, Dest: f.Dest})
	}
	return res, nil
}
