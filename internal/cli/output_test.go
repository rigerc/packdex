package cli

import (
	"bytes"
	"testing"

	"github.com/rigerc/packdex/internal/app"
)

func TestProgressPrintsOnlyMessages(t *testing.T) {
	var stderr bytes.Buffer
	var r runner
	r.env.Interactive, r.env.Stderr = true, &stderr
	p := r.progress()
	p(app.Event{Stage: app.StageDownload, Message: "", Done: 1, Total: 2, Bytes: 3, TotalBytes: 4})
	if stderr.Len() != 0 {
		t.Fatalf("a number update printed %q", stderr.String())
	}
	p(app.Event{Stage: app.StageDownload, Message: "fetching 2 files", Done: 0, Total: 0, Bytes: 0, TotalBytes: 0})
	if got := stderr.String(); got != "fetching 2 files\n" {
		t.Errorf("stderr = %q", got)
	}
}
