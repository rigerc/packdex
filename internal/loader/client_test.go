package loader

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
)

// live is a sample of the real maven's answer, newest entries dropped.
func liveJSON(versions ...string) string {
	data, _ := json.Marshal(struct {
		Versions []string `json:"versions"`
	}{versions})
	return string(data)
}

func testClient(t *testing.T, answer string, status int) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/neoforge") && !strings.HasSuffix(r.URL.Path, "/forge") {
			http.NotFound(rw, r)
			return
		}
		rw.WriteHeader(status)
		_, _ = rw.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	return New(httpx.New(httpx.Options{UserAgent: "test"}), server.URL+"/net/neoforged/")
}

func TestLatest(t *testing.T) {
	client := testClient(t, liveJSON(
		"21.0.1-beta", "21.0.2-beta", "21.0.164", "21.0.166", "21.0.167", "21.1.1",
		"20.6.144", "0.25w14craftmine.3-beta",
	), http.StatusOK)
	got, err := client.Latest(context.Background(), "1.21")
	if err != nil || got != "21.0.167" {
		t.Fatalf("Latest(1.21) = %q, %v", got, err)
	}
	got, err = client.Latest(context.Background(), "1.21.1")
	if err != nil || got != "21.1.1" {
		t.Fatalf("Latest(1.21.1) = %q, %v", got, err)
	}
}

func TestLatestBetaOnly(t *testing.T) {
	client := testClient(t, liveJSON("21.2.0-beta", "21.2.1-beta"), http.StatusOK)
	got, err := client.Latest(context.Background(), "1.21.2")
	if model.CodeOf(err) != model.CodeNoVersion || got != "" {
		t.Fatalf("Latest(1.21.2) = %q, %v", got, err)
	}
	if !strings.Contains(err.Error(), "21.2.1-beta") {
		t.Errorf("the betas are not named: %v", err)
	}
}

func TestLatestForgeLine(t *testing.T) {
	var artifact string
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		artifact = strings.TrimPrefix(r.URL.Path, "/net/neoforged/")
		_, _ = rw.Write([]byte(liveJSON("1.20.1-47.1.105", "1.20.1-47.1.106", "1.20.1-47.1.107-beta")))
	}))
	t.Cleanup(server.Close)
	client := New(httpx.New(httpx.Options{UserAgent: "test"}), server.URL+"/net/neoforged/")
	got, err := client.Latest(context.Background(), "1.20.1")
	if err != nil || got != "47.1.106" || artifact != "forge" {
		t.Fatalf("Latest(1.20.1) = %q, %v, artifact %q", got, err, artifact)
	}
}

func TestLatestUnreachable(t *testing.T) {
	client := testClient(t, "nope", http.StatusNotFound)
	if got, err := client.Latest(context.Background(), "1.21.1"); got != "" || err == nil || model.CodeOf(err) == model.CodeNoVersion {
		t.Fatalf("Latest on 404 = %q, %v", got, err)
	}
}

func TestFallback(t *testing.T) {
	for _, minecraft := range []string{"1.20.1", "1.21.1", "1.21", "26.1"} {
		if got, ok := Fallback(minecraft); !ok || got == "" {
			t.Errorf("Fallback(%q) = %q, %v", minecraft, got, ok)
		}
	}
	for _, minecraft := range []string{"1.20.3", "1.21.2", "1.21.9", "26.4", "1.19.2", ""} {
		if got, ok := Fallback(minecraft); ok {
			t.Errorf("Fallback(%q) = %q; want none", minecraft, got)
		}
	}
}

func TestSatisfies(t *testing.T) {
	for _, c := range []struct {
		version, rng string
		want         bool
	}{
		{"21.1.269", "[21.1.0,)", true},
		{"21.1.2", "[21.1.65,)", false},
		{"21.1.65", "[21.1.65,)", true},
		{"21.0.9", "[21,)", true},
		{"20.6.1", "[21,)", false},
		{"21.1.5", "[21.1.0,21.1.5]", true},
		{"21.1.5", "[21.1.0,21.1.5)", false},
		{"21.1.5", "(21.1.5,)", false},
		{"21.1.5", "[21.1.5]", true},
		{"21.1.5", "21.1.5", true},
		{"21.1.5", "21.1.6", false},
		{"21.1.9", "[20.9,21.0.9],[21.1,)", true},
		{"21.3.0", "[20.9,21.0.5),[21.4,)", false},
		{"21.0.4", "[20.9,21.0.9),[21.1,)", true},
		{"47.1.106", "[1.20.1-47.1.0,)", true},
		{"47.1.106", "[1.20.1-47.1.110,)", false},
		{"47.1.106", "[1.20.1-47.1.0,1.20.1-47.2)", true},
		{"47.1.106", "[1.20.1-47.1.0,1.20.1-47.1.100)", false},
		{"47.1.106", "1.20.1-47.1.106", true},
		{"47.1.106", "1.20.1-47.1.107", false},
		{"21.1.269", "[1.20.1-47.1.0,)", false},
		{"47.1.106", "[1.20.1-x,)", false}, // malformed bound is not satisfied
		{"21.1.269", "[21.1.269-beta,)", true},
		{"21.1.268", "[21.1.269-beta,)", false},
		{"1.21.1", "[1.20.1,1.21)", false}, // a Minecraft range, for the pack's MC version
		{"1.20.4", "[1.20.1,1.21)", true},
		{"21.1.0", "", false},
		{"21.1.0", "*", true},
		{"21.1.0", "[21,)*", false},
		{"21.1.0", "[broken", false},
		{"21.1.0", "not-a-range", false},
		{"26.1.2.130", "[26.1.0.0,)", true},
	} {
		if got := Satisfies(c.version, c.rng); got != c.want {
			t.Errorf("Satisfies(%q, %q) = %v", c.version, c.rng, got)
		}
	}
}
