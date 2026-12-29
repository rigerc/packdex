package install

import (
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestPlanTable(t *testing.T) {
	const none = ""
	entry := From{Entry: "a", File: ""}
	file := From{Entry: "", File: "files/common/p"}
	tests := []struct {
		name        string
		from        From
		n, s, d     string // contents; "" is absent
		overwrite   bool
		want        Op
		recordsNone bool
	}{
		{"new", file, "N", none, none, false, OpWrite, false},
		{"mod removed by user", entry, "N", "N", none, false, OpWrite, false},
		{"file removed, pack unchanged", file, "N", "N", none, false, OpLeave, false},
		{"file removed, pack changed", file, "N", "S", none, false, OpWrite, false},
		{"file removed, overwrite", file, "N", "N", none, true, OpWrite, false},
		{"same without state", file, "N", none, "N", false, OpRecord, false},
		{"same with state", entry, "N", "S", "N", false, OpRecord, false},
		{"untouched", file, "N", "S", "S", false, OpReplace, false},
		{"edited file", file, "N", "S", "D", false, OpKeep, false},
		{"unknown file", file, "N", none, "D", false, OpKeep, false},
		{"edited file, pack unchanged", file, "N", "N", "D", false, OpLeave, false},
		{"edited file, overwrite", file, "N", "S", "D", true, OpBackup, false},
		{"edited file, unchanged pack, overwrite", file, "N", "N", "D", true, OpBackup, false},
		{"edited mod", entry, "N", "S", "D", false, OpBackup, false},
		{"edited mod, pack unchanged", entry, "N", "N", "D", false, OpBackup, false},
		{"unknown mod", entry, "N", none, "D", false, OpBackup, false},
		{"unwanted, untouched", file, none, "S", "S", false, OpDelete, true},
		{"unwanted, edited", entry, none, "S", "D", false, OpForget, true},
		{"unwanted, edited, overwrite", file, none, "S", "D", true, OpForget, true},
		{"unwanted, gone", file, none, "S", none, false, OpDrop, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var want Wanted
			want.Files, want.Overwrite = map[string]WantedFile{}, tc.overwrite
			state := State{Side: model.SideServer, Pack: PackInfo{}, Minecraft: "", Loader: model.Loader{}, Files: map[string]FileState{}}
			disk := Disk{}
			if tc.n != none {
				var w WantedFile
				w.SHA512, w.From = tc.n, tc.from
				want.Files["p"] = w
			}
			if tc.s != none {
				state.Files["p"] = FileState{SHA512: tc.s, Size: 1, From: tc.from}
			}
			if tc.d != none {
				disk["p"] = DiskFile{Name: "p", SHA512: tc.d, Size: 1, Irregular: false}
			}
			got := PlanInstall(want, state, disk)
			if len(got) != 1 || got[0].Op != tc.want {
				t.Fatalf("got %+v, want %s", got, tc.want)
			}
			// The state always records N, also when D is kept.
			if tc.recordsNone != (got[0].Record == nil) || (got[0].Record != nil && got[0].Record.SHA512 != tc.n) {
				t.Fatalf("record = %+v", got[0].Record)
			}
		})
	}
}

func TestPlanNewFileNamesAndCase(t *testing.T) {
	var a, b WantedFile
	a.SHA512, a.From.File = "N", "files/common/p"
	b.SHA512, b.From.File = "M", "files/common/p.new"
	var want Wanted
	want.Files = map[string]WantedFile{"p": a, "p.new": b, "Case": a}
	state := State{
		Side: model.SideServer, Pack: PackInfo{}, Minecraft: "", Loader: model.Loader{},
		Files: map[string]FileState{"case": {SHA512: "N", Size: 1, From: a.From}},
	}
	disk := Disk{
		"p":    {Name: "P", SHA512: "D", Size: 1, Irregular: false},
		"case": {Name: "case", SHA512: "N", Size: 1, Irregular: false},
	}
	got := PlanInstall(want, state, disk)
	if len(got) != 3 || got[0].Path != "Case" || got[1].Path != "p" || got[2].Path != "p.new" {
		t.Fatalf("not sorted: %+v", got)
	}
	// A case change renames; it never deletes the file it just recorded.
	if got[0].Op != OpReplace || got[0].Disk.Name != "case" {
		t.Fatalf("case = %+v", got[0])
	}
	if got[1].Op != OpKeep || got[1].NewPath != "P.new.new" {
		t.Fatalf("p = %+v", got[1])
	}
}
