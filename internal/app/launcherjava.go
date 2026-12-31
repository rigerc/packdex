package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

// Warning codes for the Java settings of an instance.
const (
	// WarnJavaKept: the instance has other settings, which packdex keeps.
	WarnJavaKept model.Code = "java_kept"
	// WarnJavaNotApplied: the settings could not be read or written.
	WarnJavaNotApplied model.Code = "java_not_applied"
)

// LauncherJava is which of the pack's Java settings the instance has. A field
// that is left out is not set by the pack, or the instance has another value.
type LauncherJava struct {
	Memory    string    `json:"memory,omitempty"`
	MinMemory string    `json:"min_memory,omitempty"`
	Flags     *[]string `json:"flags,omitempty"`
	// Estimated means that Memory is packdex's estimate, since no file sets it.
	Estimated bool `json:"estimated,omitempty"`
	// Updated is true when this command changed the instance.
	Updated bool `json:"updated"`
	// Removed names settings that were switched off because the pack no longer has
	// them.
	Removed []string `json:"removed,omitempty"`
}

func newLauncherJava(s model.JavaSettings, updated bool, removed []string) LauncherJava {
	out := LauncherJava{Memory: "", MinMemory: "", Flags: s.Table().Flags, Estimated: false, Updated: updated, Removed: removed}
	if s.Memory != 0 {
		out.Memory = model.FormatMemory(s.Memory)
	}
	if s.MinMemory != 0 {
		out.MinMemory = model.FormatMemory(s.MinMemory)
	}
	return out
}

// javaField is one field of model.JavaSettings.
type javaField int

const (
	javaMemory javaField = iota
	javaMinMemory
	javaFlags
)

func (f javaField) String() string { return [...]string{"memory", "min_memory", "flags"}[f] }

// partner is the field that can share a launcher's switch with f.
func (f javaField) partner() javaField {
	switch f {
	case javaMemory:
		return javaMinMemory
	case javaMinMemory:
		return javaMemory
	default:
		return f
	}
}

// only returns s with every other field unset.
func (f javaField) only(s model.JavaSettings) model.JavaSettings {
	switch f {
	case javaMemory:
		return model.JavaSettings{Memory: s.Memory, MinMemory: 0, Flags: nil}
	case javaMinMemory:
		return model.JavaSettings{Memory: 0, MinMemory: s.MinMemory, Flags: nil}
	default:
		return model.JavaSettings{Memory: 0, MinMemory: 0, Flags: s.Flags}
	}
}

func (f javaField) isSet(s model.JavaSettings) bool   { return !f.only(s).IsZero() }
func (f javaField) same(a, b model.JavaSettings) bool { return f.only(a).Equal(f.only(b)) }
func (f javaField) isDefault(d launcher.JavaDefaults) bool {
	return [...]bool{d.Memory, d.MinMemory, d.Flags}[f]
}

// copyTo replaces the field in to by the one of from, set or not.
func (f javaField) copyTo(to *model.JavaSettings, from model.JavaSettings) {
	switch f {
	case javaMemory:
		to.Memory = from.Memory
	case javaMinMemory:
		to.MinMemory = from.MinMemory
	default:
		to.Flags = from.Flags
	}
}

// javaPlan says what to do with the Java settings of an instance.
type javaPlan struct {
	target  model.JavaSettings // what the instance should set
	record  model.JavaSettings // what packdex has written once target is there
	written []javaField
	removed []string
	kept    []javaField // the pack's value differs and is not applied
}

func (p javaPlan) changes() bool { return len(p.written)+len(p.removed) > 0 }

// planJava compares, for each field, what applies (want), what packdex last wrote
// (last) and what the instance has now (SPEC section 4.4).
func planJava(want, last model.JavaSettings, now launcher.JavaState) javaPlan {
	have := now.Settings
	var unset model.JavaSettings
	plan := javaPlan{target: have, record: unset, written: nil, removed: nil, kept: nil}
	for _, f := range []javaField{javaMemory, javaMinMemory, javaFlags} {
		ours := f.isSet(last) && f.same(last, have)
		switch {
		case !f.isSet(want) && ours:
			f.copyTo(&plan.target, unset)
			plan.removed = append(plan.removed, f.String())
		case !f.isSet(want):
			// Without a record a set value is the user's, unless it only fills up
			// the switch that packdex turned on.
			if nobodys(f, want, last, now) {
				f.copyTo(&plan.target, unset)
			}
		case f.same(want, have):
			if f.isSet(last) || !besideUsers(f, want, last, now) {
				f.copyTo(&plan.record, want)
			}
		case ours, !f.isSet(last) && nobodys(f, want, last, now):
			f.copyTo(&plan.target, want)
			f.copyTo(&plan.record, want)
			plan.written = append(plan.written, f)
		default:
			f.copyTo(&plan.record, last)
			plan.kept = append(plan.kept, f)
		}
	}
	// A size that packdex keeps for the user may not fit the other one.
	if t := plan.target; t.Memory != 0 && t.MinMemory > t.Memory {
		plan.written = slices.DeleteFunc(plan.written, func(f javaField) bool {
			if f == javaFlags {
				return false
			}
			f.copyTo(&plan.target, have)
			f.copyTo(&plan.record, last)
			plan.kept = append(plan.kept, f)
			return true
		})
	}
	return plan
}

// nobodys reports whether a field without a record holds nothing that somebody
// chose, so packdex may set it.
func nobodys(f javaField, want, last model.JavaSettings, now launcher.JavaState) bool {
	partner := f.partner()
	paired := partner != f && partner.isSet(last)
	if !f.isSet(now.Settings) {
		// Not when the user switched off what packdex had switched on. That is over
		// once the pack no longer sets the partner, whose record goes then.
		return !paired || !partner.isSet(want) || partner.isSet(now.Settings)
	}
	return f.isDefault(now.Default) && (!now.Shared || paired)
}

// besideUsers reports whether a value that happens to be the wanted one shares
// its switch with a different value of the user. Both are the user's then.
func besideUsers(f javaField, want, last model.JavaSettings, now launcher.JavaState) bool {
	partner := f.partner()
	return partner != f && now.Shared && partner.isSet(want) && !partner.isSet(last) &&
		partner.isSet(now.Settings) && !partner.same(want, now.Settings)
}

// applyJava brings the Java settings that apply to the client into a linked
// instance. local.toml is written right after the instance, so its record holds
// whatever happens next. The error is only set when the command cannot go on.
// estimate is the memory for a new instance when want has none, else 0.
func applyJava(ctx context.Context, adapter launcher.Launcher, inst launcher.Instance, packDir string, local install.Local, want model.JavaSettings, estimate int) (LauncherJava, []model.Warning, error) {
	last := local.Launcher.GetJava()
	estimated := want.Memory == 0 && estimate != 0
	if estimated {
		want.Memory = estimate
	}
	none := newLauncherJava(model.JavaSettings{Memory: 0, MinMemory: 0, Flags: nil}, false, nil)
	if want.IsZero() && last.IsZero() {
		return none, nil, nil
	}
	now, err := adapter.Java(ctx, inst)
	if err != nil {
		return none, []model.Warning{javaNotApplied(inst, "read", err)}, ctx.Err()
	}
	if !local.Launcher.Managed {
		java, warnings := compareJava(inst, local.Launcher, want, now)
		return java, warnings, nil
	}
	if want.Memory == 0 && local.Launcher.Estimated && javaMemory.isSet(last) && javaMemory.same(last, now.Settings) {
		// Keep the estimate of launcher create; only a higher minimum moves it.
		want.Memory, estimated = max(last.Memory, want.MinMemory), true
	}
	plan := planJava(want, last, now)
	var warnings []model.Warning
	if len(plan.kept) > 0 {
		warnings = append(warnings, javaKept(inst, local.Launcher, plan.kept, want, now.Settings))
	}
	if plan.changes() {
		if err := adapter.SetJava(ctx, inst, plan.target); err != nil {
			return inEffect(want, now.Settings, false, nil), append(warnings, javaNotApplied(inst, "change", err)), ctx.Err()
		}
	}
	estimated = estimated && javaMemory.same(plan.record, want)
	if !plan.record.Equal(last) || estimated != local.Launcher.Estimated {
		link := local.Launcher.WithJava(plan.record)
		link.Estimated = estimated
		local.Launcher = &link
		if err := install.WriteLocal(packDir, local); err != nil {
			return none, warnings, err
		}
	}
	out := inEffect(want, plan.target, plan.changes(), plan.removed)
	out.Estimated = estimated
	return out, warnings, nil
}

// compareJava warns when an instance that packdex must not write differs.
func compareJava(inst launcher.Instance, link *install.Launcher, want model.JavaSettings, now launcher.JavaState) (LauncherJava, []model.Warning) {
	var differ []javaField
	for _, f := range []javaField{javaMemory, javaMinMemory, javaFlags} {
		if f.isSet(want) && !f.same(want, now.Settings) {
			differ = append(differ, f)
		}
	}
	var warnings []model.Warning
	if len(differ) > 0 {
		warnings = append(warnings, javaKept(inst, link, differ, want, now.Settings))
	}
	return inEffect(want, now.Settings, false, nil), warnings
}

// inEffect reports the fields of want that the instance has.
func inEffect(want, have model.JavaSettings, updated bool, removed []string) LauncherJava {
	var both model.JavaSettings
	for _, f := range []javaField{javaMemory, javaMinMemory, javaFlags} {
		if f.same(want, have) {
			f.copyTo(&both, want)
		}
	}
	return newLauncherJava(both, updated, removed)
}

// javaKept never shows the instance's flags: they can hold a secret.
func javaKept(inst launcher.Instance, link *install.Launcher, fields []javaField, want, have model.JavaSettings) model.Warning {
	size := func(mb int) string {
		if mb == 0 {
			return "not set"
		}
		return model.FormatMemory(mb)
	}
	names := make([]string, 0, len(fields))
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		names = append(names, f.String())
		switch f {
		case javaMemory:
			parts = append(parts, fmt.Sprintf("memory is %s, not %s", size(have.Memory), size(want.Memory)))
		case javaMinMemory:
			parts = append(parts, fmt.Sprintf("min_memory is %s, not %s", size(have.MinMemory), size(want.MinMemory)))
		default:
			parts = append(parts, "the JVM flags differ")
		}
	}
	why := "packdex keeps what you changed in " + link.Name
	if !link.Managed {
		why = "packdex did not create it, so it changes nothing there"
	}
	return model.Warning{
		Code: WarnJavaKept,
		Message: fmt.Sprintf("instance %s has other Java settings than this pack: %s; %s. "+
			"Store your values with packdex java set --local, or restore the pack's in %s",
			inst.Name, strings.Join(parts, "; "), why, link.Name),
		Entries: names,
	}
}

func javaNotApplied(inst launcher.Instance, verb string, err error) model.Warning {
	message := fmt.Sprintf("cannot %s the Java settings of instance %s, so they stay as they are: %v", verb, inst.Name, err)
	var why *model.Error
	if errors.As(err, &why) && why.Hint != "" {
		message += ". " + why.Hint
	}
	return model.Warning{Code: WarnJavaNotApplied, Message: message, Entries: nil}
}

// linkJava compares a newly linked instance with the pack. It writes nothing, and
// a problem with the pack does not undo the link.
func linkJava(ctx context.Context, adapter launcher.Launcher, inst launcher.Instance, packDir string, local install.Local) []model.Warning {
	p, err := OpenPack(packDir)
	if err != nil {
		return []model.Warning{javaNotApplied(inst, "compare", err)}
	}
	want, err := mergeJava(p.Manifest, local, model.SideClient)
	if err != nil {
		return []model.Warning{javaNotApplied(inst, "compare", err)}
	}
	if want.IsZero() {
		return nil
	}
	now, err := adapter.Java(ctx, inst)
	if err != nil {
		return []model.Warning{javaNotApplied(inst, "read", err)}
	}
	if !local.Launcher.Managed {
		_, warnings := compareJava(inst, local.Launcher, want, now)
		return warnings
	}
	if kept := planJava(want, local.Launcher.GetJava(), now).kept; len(kept) > 0 {
		return []model.Warning{javaKept(inst, local.Launcher, kept, want, now.Settings)}
	}
	return nil
}
