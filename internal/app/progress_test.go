package app

import (
	"context"
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestInstallProgress(t *testing.T) {
	t.Parallel()
	w := standard(t)
	w.add("jei", "waystones")
	// An entry that the lock does not have yet, so that install resolves first.
	w.write("packdex.toml", []byte(w.read("packdex.toml")+"\n[shaders]\nshade = {}\n"))
	w.d.cacheDir = t.TempDir() // nothing downloaded yet

	var events []Event
	q := request(w.dir)
	q.To, q.Progress = t.TempDir(), func(e Event) { events = append(events, e) }
	q.Side = model.SideClient
	if _, _, err := w.d.Install(context.Background(), q); err != nil {
		t.Fatal(err)
	}

	var stages []Stage
	var messages []string
	for _, e := range events {
		stages = append(stages, e.Stage)
		if e.Message != "" {
			messages = append(messages, e.Message)
		}
	}
	if got, want := slices.Compact(stages), []Stage{StageResolve, StageDownload}; !slices.Equal(got, want) {
		t.Fatalf("stages = %v, want %v", got, want)
	}
	if want := []string{"resolving changed entries", "fetching 4 files"}; !slices.Equal(messages, want) {
		t.Errorf("messages = %q", messages)
	}
	end := events[len(events)-1]
	if end.Done != 4 || end.Total != 4 || end.TotalBytes == 0 || end.Bytes != end.TotalBytes || end.Message != "" {
		t.Errorf("end = %+v", end)
	}
}

func TestProgressWithoutReceiver(t *testing.T) {
	var p Progress
	p.say(StageRead, "reading")
	if p.downloads() != nil {
		t.Error("nobody listens, but downloads are reported")
	}
}
