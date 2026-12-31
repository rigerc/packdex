package install

import (
	"cmp"
	"maps"
	"slices"

	"github.com/rigerc/packdex/internal/gameopts"
	"github.com/rigerc/packdex/internal/model"
)

// Op is what an action does.
type Op string

// Ops, one per outcome of SPEC section 4.3.
const (
	OpWrite   Op = "write"   // put a new file
	OpRecord  Op = "record"  // already as wanted
	OpLeave   Op = "leave"   // the user changed or removed it and the pack did not
	OpReplace Op = "replace" // overwrite what packdex wrote
	OpBackup  Op = "backup"  // move the user's version to the backup folder, then write
	OpKeep    Op = "keep"    // keep the user's version and write <name>.new
	OpMerge   Op = "merge"   // add what the user's options.txt lacks
	OpDelete  Op = "delete"  // remove what packdex wrote
	OpForget  Op = "forget"  // no longer wanted but edited: keep and stop tracking
	OpDrop    Op = "drop"    // no longer wanted and already gone
)

// Warning codes of planning and applying.
const (
	WarnKeptEdit    model.Code = "kept_edit"
	WarnBackedUp    model.Code = "backed_up"
	WarnKeptRemoved model.Code = "kept_unwanted"
)

// Action is the plan for one path.
type Action struct {
	Op   Op
	Path string
	From From
	// Disk is what is at the path now; nil when nothing is.
	Disk *DiskFile
	// NewPath is where OpKeep puts the wanted version. NewDisk is what is
	// there now; NewDone says it already is the wanted version.
	NewPath string
	NewDisk *DiskFile
	NewDone bool
	// Content is what OpMerge writes.
	Content []byte
	// NoVersion marks an options.txt that the game would ignore.
	NoVersion bool
	// Record is the state entry after the action; nil removes the path.
	Record *FileState
}

// PlanInstall applies the table of SPEC section 4.3. It reads nothing, and
// the result is sorted by path.
func PlanInstall(want Wanted, state State, disk Disk) []Action {
	installed := map[string]string{} // folded path to state path
	for p := range state.Files {
		installed[model.FoldPath(p)] = p
	}
	wanted := map[string]bool{}
	for p := range want.Files {
		wanted[model.FoldPath(p)] = true
	}
	taken := func(p string) bool {
		_, known := installed[model.FoldPath(p)]
		return known || wanted[model.FoldPath(p)]
	}

	actions := make([]Action, 0, len(want.Files)+len(state.Files))
	for _, p := range slices.Sorted(maps.Keys(want.Files)) {
		n := want.Files[p]
		a := Action{
			Op: OpRecord, Path: p, From: n.From, Disk: disk.at(p), NewPath: "", NewDisk: nil, NewDone: false,
			Content: nil, NoVersion: false,
			Record: &FileState{SHA512: n.SHA512, Size: n.Size, From: n.From},
		}
		var s string
		old, inState := installed[model.FoldPath(p)]
		if inState {
			s = state.Files[old].SHA512
		}
		a.Op = decide(want.Overwrite, n, s, p, a.Disk)
		if a.Op == OpKeep {
			// The .new file goes next to the file as it is spelled on disk.
			a.NewPath = a.Disk.Name + ".new"
			for taken(a.NewPath) {
				a.NewPath += ".new"
			}
			a.NewDisk = disk.at(a.NewPath)
			a.NewDone = a.NewDisk != nil && !a.NewDisk.Irregular && a.NewDisk.SHA512 == n.SHA512
		}
		actions = append(actions, a)
	}
	for _, p := range slices.Sorted(maps.Keys(state.Files)) {
		if wanted[model.FoldPath(p)] {
			continue
		}
		s := state.Files[p]
		a := Action{
			Op: OpDrop, Path: p, From: s.From, Disk: disk.at(p), NewPath: "", NewDisk: nil, NewDone: false,
			Content: nil, NoVersion: false, Record: nil,
		}
		switch {
		case a.Disk == nil:
		case !a.Disk.Irregular && a.Disk.SHA512 == s.SHA512:
			a.Op = OpDelete
		default:
			a.Op = OpForget
		}
		actions = append(actions, a)
	}
	slices.SortFunc(actions, func(a, b Action) int { return cmp.Compare(a.Path, b.Path) })
	return actions
}

func (d Disk) at(p string) *DiskFile {
	if f, ok := d[model.FoldPath(p)]; ok {
		return &f
	}
	return nil
}

// decide is the table for a wanted file; s is "" without a state entry, which
// differs from every hash.
func decide(overwrite bool, n WantedFile, s, p string, d *DiskFile) Op {
	fromFiles := n.From.File != ""
	// A folder or link holds no content of its own to compare; checkBlocked
	// lets the write through only when the plan empties it.
	if d != nil && d.Irregular {
		return OpWrite
	}
	switch {
	case d == nil && fromFiles && s == n.SHA512 && !overwrite:
		return OpLeave
	case d == nil:
		return OpWrite
	case d.SHA512 == n.SHA512 && d.Name == p:
		return OpRecord
	case d.SHA512 == n.SHA512 || d.SHA512 == s:
		return OpReplace // also renames a file whose case changed
	case !fromFiles || overwrite:
		return OpBackup
	case s == n.SHA512:
		return OpLeave // already warned about when the pack changed it
	default:
		return OpKeep
	}
}

// warnings describes the actions a person should know about.
func warnings(actions []Action, backupDir string) []model.Warning {
	var out []model.Warning
	add := func(a Action, code model.Code, message string) {
		var entries []string
		if a.From.Entry != "" {
			entries = []string{a.From.Entry}
		}
		out = append(out, model.Warning{Code: code, Message: message, Entries: entries})
	}
	for _, a := range actions {
		if a.NoVersion {
			add(a, gameopts.WarnNoVersion, a.Path+" has key bindings but no version line, so Minecraft ignores all of it; "+gameopts.VersionHint)
		}
		switch a.Op {
		case OpKeep:
			add(a, WarnKeptEdit, a.Path+" was edited here and is kept; the pack's version is "+a.NewPath)
			if a.NewDisk != nil && !a.NewDone {
				add(a, WarnBackedUp, "the earlier "+a.NewPath+" was moved to "+backupDir)
			}
		case OpBackup:
			add(a, WarnBackedUp, a.Path+" was changed here; your version was moved to "+backupDir)
		case OpForget:
			if isOptions(a.Path) {
				continue // the game always changes it
			}
			add(a, WarnKeptRemoved, a.Path+" is no longer in the pack but was changed here, so it stays")
		default:
		}
	}
	return out
}
