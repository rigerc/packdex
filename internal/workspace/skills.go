package workspace

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/skills"
)

// SkillDirs are the folders that get a copy of the packdex agent skill: the one
// that several agents share, and the one of Claude Code. They are copies,
// because Git on Windows often checks a symlink out as a text file.
func SkillDirs() []string {
	return []string{".agents/skills/packdex", ".claude/skills/packdex"}
}

// AddSkills adds the agent skill to the plan, once for each of SkillDirs. A
// skill folder that exists is kept as a whole, so that a skill of the user is
// never mixed with this one; with update its files are brought up to date, and
// others in it stay. A folder reached through a symlink is left out and
// returned: a workspace may link one agent's skills to another's.
func (p *Plan) AddSkills(update bool) (linked []string, err error) {
	list, err := skillFiles()
	if err != nil {
		return nil, err
	}
	for _, dir := range SkillDirs() {
		if err := refuseLinks(p.Dir, dir); model.CodeOf(err) == model.CodeUnsafePath {
			linked = append(linked, dir)
			continue
		} else if err != nil {
			return nil, err
		}
		_, err := os.Lstat(filepath.Join(p.Dir, filepath.FromSlash(dir)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, ioError("cannot read "+dir, err)
		}
		items, err := p.planSkill(dir, list, err == nil && !update)
		if err != nil {
			return nil, err
		}
		p.Items = append(p.Items, items...)
	}
	return linked, nil
}

// planSkill plans one copy of the skill. With keep nothing in it changes, and
// only the files that are there are listed.
func (p *Plan) planSkill(dir string, list []File, keep bool) ([]Planned, error) {
	var items []Planned
	for _, f := range list {
		f.Path = dir + "/" + f.Path
		if err := refuseLinks(p.Dir, f.Path); err != nil && !keep {
			return nil, err
		}
		item := Planned{File: f, Decision: Skip}
		old, err := os.ReadFile(filepath.Join(p.Dir, filepath.FromSlash(f.Path))) // #nosec G304 -- inside the chosen folder
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if keep {
				continue
			}
			item.Decision = Create
		case err != nil:
			return nil, ioError("cannot read "+f.Path, err)
		case !keep && !bytes.Equal(old, f.Data):
			item.Decision = Update
		}
		items = append(items, item)
	}
	return items, nil
}

// skillFiles lists the files of the skill, relative to its folder and sorted.
func skillFiles() ([]File, error) {
	root, err := fs.Sub(skills.Packdex, "packdex")
	if err != nil {
		return nil, ioError("cannot read the agent skill", err)
	}
	var out []File
	err = fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root, path)
		if err != nil {
			return err
		}
		out = append(out, File{Path: path, Data: data, Mode: TextMode})
		return nil
	})
	if err != nil {
		return nil, ioError("cannot read the agent skill", err)
	}
	return out, nil
}
