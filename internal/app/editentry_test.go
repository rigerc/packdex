package app

import (
	"context"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func sidePtr(s model.Side) *model.Side          { return &s }
func channelPtr(c model.Channel) *model.Channel { return &c }
func boolPtr(b bool) *bool                      { return &b }
func strPtr(s string) *string                   { return &s }
func (w *world) edit(q EditEntryRequest) (EditEntryResult, error) {
	w.t.Helper()
	q.WorkDir = w.dir
	res, _, err := w.d.EditEntry(context.Background(), q)
	return res, err
}

func TestEditEntrySideAndOptionalLeaveTheLockAlone(t *testing.T) {
	w := standard(t)
	w.add("jei")
	lockBefore := w.read("packdex.lock")

	res, err := w.edit(EditEntryRequest{Key: "jei", Side: sidePtr(model.SideClient), Optional: boolPtr(true)})
	if err != nil || !res.Changed || res.Side != model.SideClient || !res.Optional || len(res.Changes) != 0 {
		t.Fatalf("edit = %+v, %v", res, err)
	}
	if w.read("packdex.lock") != lockBefore {
		t.Error("the lock changed")
	}
	toml := w.read("packdex.toml")
	if !strings.Contains(toml, "# My pack, keep this comment") || !strings.Contains(toml, `side = "client"`) || !strings.Contains(toml, "optional = true") {
		t.Errorf("packdex.toml:\n%s", toml)
	}
	if e := w.pack().Manifest.Mods["jei"]; e.Side != model.SideClient || !e.Optional {
		t.Errorf("entry = %+v", e)
	}

	// The same again changes nothing, and clearing goes back.
	before := w.both()
	if res, err := w.edit(EditEntryRequest{Key: "jei", Side: sidePtr(model.SideClient)}); err != nil || res.Changed || w.both() != before {
		t.Errorf("repeat = %+v, %v", res, err)
	}
	if res, err := w.edit(EditEntryRequest{Key: "jei", Side: sidePtr(""), Optional: boolPtr(false)}); err != nil || !res.Changed {
		t.Fatalf("clear = %+v, %v", res, err)
	}
	if e := w.pack().Manifest.Mods["jei"]; e.Side != "" || e.Optional {
		t.Errorf("entry = %+v", e)
	}
}

func TestEditEntryChannelResolvesAgain(t *testing.T) {
	w := standard(t)
	w.add("jei")
	w.release(model.Modrinth, mrJEI, "2.0-beta", makeJar(t, "jei", "2"))
	w.of(model.Modrinth).releases[mrJEI][0].Channel = model.ChannelBeta
	if v := w.pack().Lock.Entries["jei"].Version; v != "1.0" {
		t.Fatalf("version before = %s", v)
	}

	res, err := w.edit(EditEntryRequest{Key: "jei", Channel: channelPtr(model.ChannelBeta)})
	if err != nil || !res.Changed || res.Channel != model.ChannelBeta {
		t.Fatalf("edit = %+v, %v", res, err)
	}
	if len(res.Changes) != 1 || res.Changes[0].Action != ActionUpdated || res.Changes[0].To != "2.0-beta" {
		t.Errorf("changes = %+v", res.Changes)
	}
	if e := w.pack().Lock.Entries["jei"]; e.Version != "2.0-beta" || e.Request.Channel != model.ChannelBeta {
		t.Errorf("lock entry = %+v", e)
	}
	if _, _, err := w.d.Pin(context.Background(), w.dir, "jei", "", false); err != nil {
		t.Fatal(err)
	}
	list, _, err := w.d.List(ListRequest{WorkDir: w.dir})
	if err != nil || len(list.Entries) != 1 || list.Entries[0].Channel != model.ChannelBeta || list.Entries[0].Pin != "2.0-beta" {
		t.Errorf("list = %+v, %v", list, err)
	}
}

func TestEditEntryFailuresWriteNothing(t *testing.T) {
	w := standard(t)
	w.add("waystones")
	before := w.both()
	for name, c := range map[string]struct {
		q    EditEntryRequest
		code model.Code
	}{
		"nothing":    {EditEntryRequest{Key: "waystones"}, model.CodeUsage},
		"bad side":   {EditEntryRequest{Key: "waystones", Side: sidePtr("left")}, model.CodeUsage},
		"bad chan":   {EditEntryRequest{Key: "waystones", Channel: channelPtr("nightly")}, model.CodeUsage},
		"unknown":    {EditEntryRequest{Key: "nope", Side: sidePtr(model.SideBoth)}, model.CodeNotFound},
		"dependency": {EditEntryRequest{Key: "balm", Side: sidePtr(model.SideBoth)}, model.CodeUsage},
	} {
		if _, err := w.edit(c.q); model.CodeOf(err) != c.code || w.both() != before {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestEditPack(t *testing.T) {
	w := standard(t)
	w.add("jei")
	lockBefore := w.read("packdex.lock")

	res, err := w.d.EditPack(EditPackRequest{WorkDir: w.dir, Name: strPtr("Renamed"), Version: strPtr("0.2.0"), Summary: strPtr("About it")})
	if err != nil || !res.Changed || res.Name != "Renamed" || res.Version != "0.2.0" || res.Summary != "About it" {
		t.Fatalf("edit = %+v, %v", res, err)
	}
	toml := w.read("packdex.toml")
	if !strings.Contains(toml, "# My pack, keep this comment") || !strings.Contains(toml, `name = "Renamed"`) || !strings.Contains(toml, `summary = "About it"`) {
		t.Errorf("packdex.toml:\n%s", toml)
	}
	if w.read("packdex.lock") != lockBefore {
		t.Error("the lock changed")
	}
	w.pack() // still current

	before := w.both()
	if res, err := w.d.EditPack(EditPackRequest{WorkDir: w.dir, Name: strPtr("Renamed")}); err != nil || res.Changed || w.both() != before {
		t.Errorf("repeat = %+v, %v", res, err)
	}
	for name, q := range map[string]EditPackRequest{
		"nothing":    {},
		"empty name": {Name: strPtr("")},
	} {
		q.WorkDir = w.dir
		if _, err := w.d.EditPack(q); err == nil || w.both() != before {
			t.Errorf("%s: %v", name, err)
		}
	}
}
