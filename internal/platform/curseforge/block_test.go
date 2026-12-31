package curseforge

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/model"
)

func TestSharedBlock(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	block := NewBlock(func() time.Time { return now })
	blocked := true
	handle := func(*http.Request, string) (int, string) {
		if blocked {
			return http.StatusTooManyRequests, ""
		}
		return http.StatusOK, data(modOf(t, 5, classMods, "five"))
	}
	ask := func(want model.Code, requests int) *Client {
		t.Helper()
		c, a := newClient(t, handle)
		c.ShareBlock(block)
		_, err := c.Project(context.Background(), "5")
		if model.CodeOf(err) != want && (want != "" || err != nil) {
			t.Fatalf("err = %v, want %q", err, want)
		}
		if len(a.requests) != requests {
			t.Fatalf("%d requests, want %d", len(a.requests), requests)
		}
		return c
	}
	ask(model.CodeRateLimited, 1)
	blocked = false
	now = now.Add(blockFor - time.Second)
	during := ask(model.CodeRateLimited, 0)
	now = now.Add(time.Second)
	ask("", 1)
	// A client that met the block stays blocked for its run.
	if _, err := during.Project(context.Background(), "5"); model.CodeOf(err) != model.CodeRateLimited {
		t.Fatalf("err = %v", err)
	}
	if NewBlock(nil).refusal() != nil {
		t.Fatal("a new block blocks")
	}
}
