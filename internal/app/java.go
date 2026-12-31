package app

import (
	"errors"
	"slices"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// JavaOrigin says where a Java setting comes from.
type JavaOrigin string

// Origins of a Java setting.
const (
	JavaUnset JavaOrigin = "unset"
	JavaPack  JavaOrigin = "pack"  // packdex.toml
	JavaLocal JavaOrigin = "local" // .packdex/local.toml, which wins
	// JavaEstimate is the memory packdex worked out because neither file sets it.
	JavaEstimate JavaOrigin = "estimate"
)

const localFilename = ".packdex/local.toml"

// JavaMemory is one effective memory size, "" when unset.
type JavaMemory struct {
	Value string     `json:"value"`
	From  JavaOrigin `json:"from"`
}

// JavaFlags is the effective list of JVM flags. An empty list that is not unset
// means no flags.
type JavaFlags struct {
	Value []string   `json:"value"`
	From  JavaOrigin `json:"from"`
}

// JavaView is what applies to one side.
type JavaView struct {
	Memory    JavaMemory `json:"memory"`
	MinMemory JavaMemory `json:"min_memory"`
	Flags     JavaFlags  `json:"flags"`
}

// JavaResult is the data of packdex java.
type JavaResult struct {
	Client JavaView `json:"client"`
	Server JavaView `json:"server"`
}

// JavaChange is the data of packdex java set and unset.
type JavaChange struct {
	Side    model.Side `json:"side"`
	File    string     `json:"file"`
	Changed bool       `json:"changed"`
	// Format is the new format of packdex.toml when the change raised it.
	Format int `json:"format,omitempty"`
	// Effective is what applies on this computer after the change.
	Effective JavaView `json:"effective"`
}

// JavaSetRequest names the fields to change. nil leaves a size alone and ""
// removes it.
type JavaSetRequest struct {
	Dir       string
	Side      model.Side
	Local     bool // change local.toml instead of packdex.toml
	Memory    *string
	MinMemory *string
	// Flags replaces the list when SetFlags is true: nil removes it, and an empty
	// list means no flags.
	Flags    []string
	SetFlags bool
}

// EffectiveJava opens the pack around dir and returns the Java settings of a
// side as they apply on this computer: the pack's, with local.toml over them.
func (d *Deps) EffectiveJava(dir string, side model.Side) (model.JavaSettings, error) {
	p, local, err := d.openJava(dir)
	if err != nil {
		return model.JavaSettings{}, err
	}
	return mergeJava(p.Manifest, local, side)
}

func (d *Deps) openJava(dir string) (*Pack, install.Local, error) {
	p, err := d.openFrom(dir)
	if err != nil {
		return nil, install.Local{}, err
	}
	local, err := install.ReadLocal(p.Dir)
	return p, local, err
}

func mergeJava(m *manifest.Manifest, local install.Local, side model.Side) (model.JavaSettings, error) {
	merged, err := model.MergeJava(m.Java.Get(side), local.GetJava(side))
	if err != nil {
		return model.JavaSettings{}, &model.Error{
			Code: model.CodeManifestInvalid, Message: "the " + string(side) + " Java settings of packdex.toml and local.toml do not fit together: " + err.Error(),
			Hint: "Run packdex java to see where each value comes from, then change one with packdex java set", Entries: nil, Err: nil,
		}
	}
	return merged, nil
}

// javaView shows the values of both files even when they do not fit together,
// and warns then.
func javaView(m *manifest.Manifest, local install.Local, side model.Side) (JavaView, []model.Warning) {
	pack, mine := m.Java.Get(side), local.GetJava(side)
	size := func(pack, mine int) JavaMemory {
		switch {
		case mine != 0:
			return JavaMemory{Value: model.FormatMemory(mine), From: JavaLocal}
		case pack != 0:
			return JavaMemory{Value: model.FormatMemory(pack), From: JavaPack}
		default:
			return JavaMemory{Value: "", From: JavaUnset}
		}
	}
	view := JavaView{
		Memory: size(pack.Memory, mine.Memory), MinMemory: size(pack.MinMemory, mine.MinMemory),
		Flags: JavaFlags{Value: []string{}, From: JavaUnset},
	}
	switch {
	case mine.Flags != nil:
		view.Flags = JavaFlags{Value: mine.Flags, From: JavaLocal}
	case pack.Flags != nil:
		view.Flags = JavaFlags{Value: pack.Flags, From: JavaPack}
	}
	if _, err := mergeJava(m, local, side); err != nil {
		return view, []model.Warning{{Code: model.CodeOf(err), Message: err.Error(), Entries: nil}}
	}
	return view, nil
}

// Java shows the Java settings of both sides and where each comes from.
func (d *Deps) Java(dir string) (JavaResult, []model.Warning, error) {
	var res JavaResult
	p, local, err := d.openJava(dir)
	if err != nil {
		return res, nil, err
	}
	client, warnings := javaView(p.Manifest, local, model.SideClient)
	server, more := javaView(p.Manifest, local, model.SideServer)
	return JavaResult{Client: client, Server: server}, slices.Concat(warnings, more), nil
}

// JavaSet changes the named fields for one side.
func (d *Deps) JavaSet(q JavaSetRequest) (JavaChange, []model.Warning, error) {
	if q.Memory == nil && q.MinMemory == nil && !q.SetFlags {
		return JavaChange{}, nil, usage("nothing to set", "Give --memory, --min-memory, or JVM flags after --")
	}
	return d.changeJava(q.Dir, q.Side, q.Local, func(s model.JavaSettings) (model.JavaSettings, error) {
		for _, f := range []struct {
			flag string
			text *string
			to   *int
		}{{"--memory", q.Memory, &s.Memory}, {"--min-memory", q.MinMemory, &s.MinMemory}} {
			switch {
			case f.text == nil:
			case *f.text == "":
				*f.to = 0
			default:
				mb, err := model.ParseMemory(*f.text)
				if err != nil {
					return s, wrapUsage(f.flag+": ", err)
				}
				*f.to = mb
			}
		}
		if q.SetFlags {
			s.Flags = q.Flags
		}
		return s, s.Check()
	})
}

// JavaUnset removes the table of one side.
func (d *Deps) JavaUnset(dir string, side model.Side, local bool) (JavaChange, []model.Warning, error) {
	return d.changeJava(dir, side, local, func(model.JavaSettings) (model.JavaSettings, error) {
		return model.JavaSettings{Memory: 0, MinMemory: 0, Flags: nil}, nil
	})
}

func (d *Deps) changeJava(dir string, side model.Side, toLocal bool, edit func(model.JavaSettings) (model.JavaSettings, error)) (JavaChange, []model.Warning, error) {
	out := JavaChange{Side: side, File: manifest.Filename, Changed: false, Format: 0, Effective: JavaView{}}
	p, local, err := d.openJava(dir)
	if err != nil {
		return out, nil, err
	}
	if toLocal {
		out.File = localFilename
		local, out.Changed, err = changeLocalJava(p, local, side, edit)
	} else {
		format := p.Manifest.Format
		out.Changed, err = changePackJava(p, side, edit)
		if p.Manifest.Format != format {
			out.Format = p.Manifest.Format
		}
	}
	if err != nil {
		return JavaChange{}, nil, err
	}
	var warnings []model.Warning
	out.Effective, warnings = javaView(p.Manifest, local, side)
	return out, warnings, nil
}

func changeLocalJava(p *Pack, local install.Local, side model.Side, edit func(model.JavaSettings) (model.JavaSettings, error)) (install.Local, bool, error) {
	old := local.GetJava(side)
	next, err := edit(old)
	if err != nil {
		return local, false, err
	}
	if next.Equal(old) {
		return local, false, nil
	}
	changed := local.SetJava(side, next)
	// The pack may set the other half of a pair that does not fit. Whoever changes
	// the pack instead only gets a warning: their local.toml is not its problem.
	if _, err := mergeJava(p.Manifest, changed, side); err != nil {
		return local, false, wrapUsage("", err)
	}
	return changed, true, install.WriteLocal(p.Dir, changed)
}

func changePackJava(p *Pack, side model.Side, edit func(model.JavaSettings) (model.JavaSettings, error)) (bool, error) {
	next, err := edit(p.Manifest.Java.Get(side))
	if err != nil {
		return false, err
	}
	src, err := manifest.SetJava(p.Source, side, next)
	if err != nil {
		return false, err
	}
	if slices.Equal(src, p.Source) {
		return false, nil
	}
	if err := p.setSource(src); err != nil {
		return false, err
	}
	return true, p.saveManifest()
}

// wrapUsage blames what the user typed, keeping the hint.
func wrapUsage(prefix string, err error) error {
	hint := ""
	var e *model.Error
	if errors.As(err, &e) {
		hint = e.Hint
	}
	return usage(prefix+err.Error(), hint)
}
