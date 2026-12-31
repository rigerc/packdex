package app

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/memory"
	"github.com/rigerc/packdex/internal/model"
)

// WarnMemoryLow means that the instance or this computer has less memory than the
// estimate of the pack.
const WarnMemoryLow model.Code = "memory_low"

// MemorySide is what one side of the pack needs.
type MemorySide struct {
	Mods     int    `json:"mods"`
	JarMiB   int    `json:"jar_mib"`
	Estimate string `json:"estimate"`
	// Memory is the maximum heap that applies on this computer: the one set for
	// the pack or here, else the estimate as far as the computer allows.
	Memory JavaMemory `json:"memory"`
}

// MemoryComputer is the memory of this computer.
type MemoryComputer struct {
	Total string `json:"total"`
	Limit string `json:"limit"` // the most an estimate may use
}

// MemoryInstance is the linked launcher instance.
type MemoryInstance struct {
	Launcher string `json:"launcher"`
	Instance string `json:"instance"`
	Memory   string `json:"memory,omitempty"` // left out when it is unknown
}

// MemoryResult is the data of packdex memory.
type MemoryResult struct {
	Client   MemorySide      `json:"client"`
	Server   MemorySide      `json:"server"`
	Computer *MemoryComputer `json:"computer,omitempty"` // nil when it is unknown
	Instance *MemoryInstance `json:"instance,omitempty"` // nil without a link
}

// MemoryRequest describes `memory`.
type MemoryRequest struct {
	WorkDir string
	Streams LauncherStreams
	Environ []string
}

// memoryNeed is the estimate for one side, in MiB.
type memoryNeed struct {
	side     model.Side
	contents memory.Contents
	needed   int
	usable   int // needed, as far as this computer allows
}

// atLeast is the heap to use beside a starting heap, which must not be more.
func (n memoryNeed) atLeast(minMemory int) int { return max(n.usable, minMemory) }

// warnings says when the computer is too small for the pack.
func (n memoryNeed) warnings() []model.Warning {
	if n.usable >= n.needed {
		return nil
	}
	return []model.Warning{{
		Code: WarnMemoryLow,
		Message: fmt.Sprintf("the %s needs about %s of memory, but this computer can only give it %s",
			n.side, model.FormatMemory(n.needed), model.FormatMemory(n.usable)),
		Entries: nil,
	}}
}

// memoryNeed estimates one side from the lock, which must be current.
func (d *Deps) memoryNeed(p *Pack, side model.Side) (memoryNeed, error) {
	contents, err := packContents(p, side)
	if err != nil {
		return memoryNeed{}, err
	}
	need := memoryNeed{side: side, contents: contents, needed: memory.Estimate(side, contents), usable: 0}
	need.usable = need.needed
	if limit := memory.Limit(d.totalMemory()); limit != 0 {
		need.usable = min(need.needed, limit)
	}
	return need, nil
}

// packContents sums up what an install of one side puts into the game folder.
func packContents(p *Pack, side model.Side) (memory.Contents, error) {
	files, err := install.SideFiles(p.Dir, side)
	if err != nil {
		return memory.Contents{}, err
	}
	for key, e := range p.Lock.Entries {
		if rule, _, _ := p.Manifest.Find(key); rule.StartsOn() && e.EffectiveSide(p.Manifest, key).On(side) {
			files[e.Path()] = e.File().Size
		}
	}
	var c memory.Contents
	for name, size := range files {
		switch path.Dir(name) {
		case model.TypeMod.Folder():
			if strings.HasSuffix(strings.ToLower(name), ".jar") {
				c.Mods++
				c.JarBytes += size
			}
		case model.TypeResourcePack.Folder():
			c.ResourcePackBytes += size
		case model.TypeShader.Folder():
			c.Shaders = true
		}
	}
	return c, nil
}

// createMemory is the memory for a new instance of a pack that sets none, or 0
// when the lock cannot tell yet.
func (d *Deps) createMemory(p *Pack, minMemory int) (int, []model.Warning) {
	if p.CheckLock() != nil {
		return 0, nil
	}
	need, err := d.memoryNeed(p, model.SideClient)
	if err != nil || need.contents.Mods == 0 {
		return 0, nil // the install reports what is wrong with files/
	}
	return need.atLeast(minMemory), need.warnings()
}

// playMemory warns when play is about to start an instance with less memory than
// the estimate. It only looks: a launcher that cannot be read is no reason to
// warn, and one is not read when the memory is set. The pack is read again,
// since the install can change its lock.
func (d *Deps) playMemory(ctx context.Context, adapter launcher.Launcher, inst launcher.Instance, packDir string) []model.Warning {
	p, local, err := d.openJava(packDir)
	if err != nil || local.Launcher == nil {
		return nil
	}
	if want, err := mergeJava(p.Manifest, local, model.SideClient); err != nil || want.Memory != 0 {
		return nil
	}
	now, err := adapter.Java(ctx, inst)
	if err != nil {
		return nil
	}
	return d.lowMemory(p, local, inst.Name, now)
}

// lowMemory compares the memory of the linked instance with the estimate.
func (d *Deps) lowMemory(p *Pack, local install.Local, instance string, now launcher.JavaState) []model.Warning {
	want, err := mergeJava(p.Manifest, local, model.SideClient)
	if err != nil || want.Memory != 0 { // whoever set it knows better
		return nil
	}
	need, err := d.memoryNeed(p, model.SideClient)
	if err != nil || now.Maximum == 0 || now.Maximum >= need.usable {
		return nil
	}
	want.Memory = need.atLeast(want.MinMemory)
	size := model.FormatMemory(want.Memory)
	how := "Raise it in " + local.Launcher.Name
	if local.Launcher.Managed && slices.Contains(planJava(want, local.Launcher.GetJava(), now).written, javaMemory) {
		how = "Run packdex java set --local --memory " + size + " to change it with the next packdex play"
	}
	return []model.Warning{{
		Code: WarnMemoryLow,
		Message: fmt.Sprintf("instance %s has %s of memory, but this pack needs about %s. %s",
			instance, model.FormatMemory(now.Maximum), size, how),
		Entries: nil,
	}}
}

// Memory shows how much memory the pack needs and has (SPEC section 2.5).
func (d *Deps) Memory(ctx context.Context, q MemoryRequest) (MemoryResult, []model.Warning, error) {
	var res MemoryResult
	p, local, err := d.openJava(q.WorkDir)
	if err != nil {
		return res, nil, err
	}
	if err := p.CheckLock(); err != nil {
		return res, nil, err
	}
	var warnings []model.Warning
	for _, s := range []struct {
		side model.Side
		to   *MemorySide
	}{{model.SideClient, &res.Client}, {model.SideServer, &res.Server}} {
		need, err := d.memoryNeed(p, s.side)
		if err != nil {
			return res, warnings, err
		}
		view, found := javaView(p.Manifest, local, s.side)
		warnings = append(warnings, found...)
		if view.Memory.From == JavaUnset {
			view.Memory = estimated(need.atLeast(minMemory(p, local, s.side)))
			warnings = append(warnings, need.warnings()...)
		}
		*s.to = MemorySide{
			Mods: need.contents.Mods, JarMiB: need.contents.JarMiB(), Estimate: model.FormatMemory(need.needed), Memory: view.Memory,
		}
	}
	if total := d.totalMemory(); total != 0 {
		res.Computer = &MemoryComputer{Total: model.FormatMemory(total), Limit: model.FormatMemory(memory.Limit(total))}
	}
	if local.Launcher != nil {
		instance, found := d.memoryInstance(ctx, q, p, local)
		res.Instance = &instance
		warnings = append(warnings, found...)
	}
	return res, warnings, ctx.Err()
}

func minMemory(p *Pack, local install.Local, side model.Side) int {
	if mine := local.GetJava(side).MinMemory; mine != 0 {
		return mine
	}
	return p.Manifest.Java.Get(side).MinMemory
}

func estimated(mib int) JavaMemory {
	return JavaMemory{Value: model.FormatMemory(mib), From: JavaEstimate}
}

// memoryInstance reads the linked instance. A launcher that cannot be read does
// not stop the command, which is about the pack.
func (d *Deps) memoryInstance(ctx context.Context, q MemoryRequest, p *Pack, local install.Local) (MemoryInstance, []model.Warning) {
	link := *local.Launcher
	out := MemoryInstance{Launcher: link.Name, Instance: link.Instance, Memory: ""}
	inst := launcher.Instance{Name: link.Instance, Path: "", Minecraft: "", Loader: "", LoaderVersion: ""}
	unread := func(err error) []model.Warning { return []model.Warning{javaNotApplied(inst, "read", err)} }
	adapter, err := d.openLauncher(model.LauncherName(link.Name), q.Streams, q.Environ)
	if err != nil {
		return out, unread(err)
	}
	now, err := adapter.Java(ctx, inst)
	if err != nil {
		return out, unread(err)
	}
	if now.Maximum != 0 {
		out.Memory = model.FormatMemory(now.Maximum)
	}
	return out, d.lowMemory(p, local, inst.Name, now)
}
