package loader

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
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
	return New(httpx.New(httpx.Options{UserAgent: "test"}), Endpoints{NeoForge: server.URL + "/net/neoforged/", Fabric: "", Quilt: ""})
}

func TestLatest(t *testing.T) {
	client := testClient(t, liveJSON(
		"21.0.1-beta", "21.0.2-beta", "21.0.164", "21.0.166", "21.0.167", "21.1.1",
		"20.6.144", "0.25w14craftmine.3-beta",
	), http.StatusOK)
	got, err := client.Latest(context.Background(), model.LoaderNeoForge, "1.21")
	if err != nil || got != "21.0.167" {
		t.Fatalf("Latest(1.21) = %q, %v", got, err)
	}
	got, err = client.Latest(context.Background(), model.LoaderNeoForge, "1.21.1")
	if err != nil || got != "21.1.1" {
		t.Fatalf("Latest(1.21.1) = %q, %v", got, err)
	}
}

func TestLatestBetaOnly(t *testing.T) {
	client := testClient(t, liveJSON("21.2.0-beta", "21.2.1-beta"), http.StatusOK)
	got, err := client.Latest(context.Background(), model.LoaderNeoForge, "1.21.2")
	if model.CodeOf(err) != model.CodeNoVersion || got != "" {
		t.Fatalf("Latest(1.21.2) = %q, %v", got, err)
	}
	if !strings.Contains(err.Error(), "21.2.1-beta") {
		t.Errorf("the betas are not named: %v", err)
	}
}

// TestList: the releases of one line, newest first, without betas or other
// lines.
func TestList(t *testing.T) {
	client := testClient(t, liveJSON(
		"21.1.2", "21.1.10", "21.1.1", "21.0.167", "21.2.0-beta", "20.6.144",
	), http.StatusOK)
	got, err := client.List(context.Background(), model.LoaderNeoForge, "1.21.1")
	if err != nil {
		t.Fatalf("List(1.21.1): %v", err)
	}
	want := []string{"21.1.10", "21.1.2", "21.1.1"}
	if !slices.Equal(got, want) {
		t.Fatalf("List(1.21.1) = %v, want %v", got, want)
	}
	// A line with only betas lists nothing and says why.
	if got, err := client.List(context.Background(), model.LoaderNeoForge, "1.21.2"); err != nil || len(got) != 0 {
		t.Fatalf("List(1.21.2) = %v, %v", got, err)
	}
}

func TestLatestForgeLine(t *testing.T) {
	var artifact string
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		artifact = strings.TrimPrefix(r.URL.Path, "/net/neoforged/")
		_, _ = rw.Write([]byte(liveJSON("1.20.1-47.1.105", "1.20.1-47.1.106", "1.20.1-47.1.107-beta")))
	}))
	t.Cleanup(server.Close)
	client := New(httpx.New(httpx.Options{UserAgent: "test"}), Endpoints{NeoForge: server.URL + "/net/neoforged/", Fabric: "", Quilt: ""})
	got, err := client.Latest(context.Background(), model.LoaderNeoForge, "1.20.1")
	if err != nil || got != "47.1.106" || artifact != "forge" {
		t.Fatalf("Latest(1.20.1) = %q, %v, artifact %q", got, err, artifact)
	}
}

func TestLatestUnreachable(t *testing.T) {
	client := testClient(t, "nope", http.StatusNotFound)
	if got, err := client.Latest(context.Background(), model.LoaderNeoForge, "1.21.1"); got != "" || err == nil || model.CodeOf(err) == model.CodeNoVersion {
		t.Fatalf("Latest on 404 = %q, %v", got, err)
	}
}

func TestFallback(t *testing.T) {
	for _, minecraft := range []string{"1.20.1", "1.21.1", "1.21", "1.21.10", "1.21.11", "26.1.2", "26.2", "26.3"} {
		if got, ok := (neoforgeLoader{}).Fallback(minecraft); !ok || got == "" {
			t.Errorf("Fallback(%q) = %q, %v", minecraft, got, ok)
		}
	}
	for _, minecraft := range []string{"1.20.3", "1.21.2", "1.21.9", "26.1", "26.1.1", "26.4", "1.19.2", ""} {
		if got, ok := (neoforgeLoader{}).Fallback(minecraft); ok {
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
		{"21.1.5", "21.1.6", true}, // bare: a recommendation,
		{"21.1.9", "[20.9,21.0.9],[21.1,)", true},
		{"21.3.0", "[20.9,21.0.5),[21.4,)", false},
		{"21.0.4", "[20.9,21.0.9),[21.1,)", true},
		{"47.1.106", "[1.20.1-47.1.0,)", true},
		{"47.1.106", "[1.20.1-47.1.110,)", false},
		{"47.1.106", "[1.20.1-47.1.0,1.20.1-47.2)", true},
		{"47.1.106", "[1.20.1-47.1.0,1.20.1-47.1.100)", false},
		{"47.1.106", "1.20.1-47.1.106", true},
		{"47.1.106", "1.20.1-47.1.107", true},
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
		{"21.1.0", "not-a-range", true},
		{"21.1.0", "[21.1.x,)", false},
		{"26.1.2.130", "[26.1.0.0,)", true},
	} {
		if got, _ := Satisfies(c.version, c.rng); got != c.want {
			t.Errorf("Satisfies(%q, %q) = %v", c.version, c.rng, got)
		}
	}
}

func TestSatisfiesReadable(t *testing.T) {
	for rng, want := range map[string]bool{
		"[21,)": true, "[99,)": true, "21.1": true, "[21.1.5]": true,
		"": false, "[broken": false, "[21,)*": false, "[99,21.x]": false, "[21.x,)": false, "[x]": false, "[21,),22": false,
	} {
		if _, got := Satisfies("21.1.0", rng); got != want {
			t.Errorf("Satisfies(%q) readable = %v", rng, got)
		}
	}
}

func TestCheckRequirements(t *testing.T) {
	for _, c := range []struct {
		name, minecraft, version, id, rng string
		unmet, unreadable                 bool
	}{
		{"met", "1.21.1", "21.1.200", "neoforge", "[21.1,)", false, false},
		{"unmet", "1.21.1", "21.1.200", "neoforge", "[21.1.201,)", true, false},
		{"1.21 mod on 1.21.1", "1.21.1", "21.1.200", "minecraft", "[1.21,1.21.1)", false, false},
		{"21.0 loader on 1.21.1", "1.21.1", "21.1.200", "neoforge", "[21.0.100,21.1)", false, false},
		{"1.21.7 mod on 1.21.8", "1.21.8", "21.8.57", "minecraft", "[1.21.7]", false, false},
		{"21.7 loader on 1.21.8", "1.21.8", "21.8.57", "neoforge", "[21.7,21.8)", false, false},
		{"no alias on 1.21.4", "1.21.4", "21.4.161", "minecraft", "[1.21.3]", true, false},
		{"unreadable", "1.21.1", "21.1.200", "minecraft", "[1.21,1.21.x]", false, true},
	} {
		got := CheckRequirements(c.minecraft, model.Loader{Name: model.LoaderNeoForge, Version: c.version}, map[string][]model.Requirement{c.id: {{Range: c.rng, Side: model.SideBoth}}, "other": {{Range: "[99,)"}}})
		if c.unmet || c.unreadable {
			if len(got) != 1 || got[0].ID != c.id || (len(got[0].Ranges) > 0) != c.unmet || (len(got[0].Unreadable) > 0) != c.unreadable {
				t.Errorf("%s: %+v", c.name, got)
			}
		} else if len(got) != 0 {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestLatestFollowsMinecraftPatch(t *testing.T) {
	// From 26.1 on, 26.1.2.x is for Minecraft 26.1.2 only.
	client := testClient(t, liveJSON("26.1.0.19-beta", "26.1.2.129", "26.1.2.130"), http.StatusOK)
	if got, err := client.Latest(context.Background(), model.LoaderNeoForge, "26.1.2"); err != nil || got != "26.1.2.130" {
		t.Fatalf("Latest(26.1.2) = %q, %v", got, err)
	}
	if got, err := client.Latest(context.Background(), model.LoaderNeoForge, "26.1"); model.CodeOf(err) != model.CodeNoVersion || !strings.Contains(err.Error(), "26.1.0.19-beta") {
		t.Fatalf("Latest(26.1) = %q, %v", got, err)
	}
}

// TestNewestWithRelease: a Minecraft version with only betas is passed over.
func TestNewestWithRelease(t *testing.T) {
	client := testClient(t, liveJSON("21.4.0-beta", "21.1.2", "21.0.167"), http.StatusOK)
	got, err := client.NewestWithRelease(context.Background(), model.LoaderNeoForge, []string{"1.21.4", "1.21.1", "1.21"})
	if err != nil || got != "1.21.1" {
		t.Errorf("got %q, %v; want 1.21.1", got, err)
	}
	if got, err = client.NewestWithRelease(context.Background(), model.LoaderNeoForge, []string{"1.21.4"}); err != nil || got != "" {
		t.Errorf("only betas: got %q, %v", got, err)
	}
	down := testClient(t, "", http.StatusNotFound)
	if got, err = down.NewestWithRelease(context.Background(), model.LoaderNeoForge, []string{"1.21.1"}); err == nil {
		t.Errorf("no list: got %q without an error", got)
	}
}

// metaClient answers as the meta services of Fabric and Quilt do.
func metaClient(t *testing.T, answers map[string]string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		answer, ok := answers[r.URL.Path]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	return New(httpx.New(httpx.Options{UserAgent: "test"}), Endpoints{NeoForge: "", Fabric: server.URL + "/f/", Quilt: server.URL + "/q/"})
}

func TestMetaReleases(t *testing.T) {
	c := metaClient(t, map[string]string{
		"/f/game":   `[{"version":"26.1","stable":true},{"version":"1.21.1","stable":true},{"version":"1.21","stable":true}]`,
		"/f/loader": `[{"version":"0.20.1","stable":false},{"version":"0.20.0","stable":true},{"version":"0.19.5","stable":false},{"version":"0.4.0+build.121","stable":false}]`,
		"/q/game":   `[{"version":"1.21.1","stable":true}]`,
		"/q/loader": `[{"version":"0.31.0-beta.9"},{"version":"0.29.2"},{"version":"0.30.2"}]`,
	})
	for _, tt := range []struct {
		name, minecraft string
		want            []string
	}{
		{model.LoaderFabric, "1.21.1", []string{"0.20.0", "0.20.1", "0.19.5"}}, // the recommended one first
		{model.LoaderFabric, "1.21.0", []string{"0.20.0", "0.20.1", "0.19.5"}},
		{model.LoaderQuilt, "1.21.1", []string{"0.30.2", "0.29.2"}},
	} {
		got, err := c.List(t.Context(), tt.name, tt.minecraft)
		if err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("List(%s, %s) = %v, %v", tt.name, tt.minecraft, got, err)
		}
		if latest, err := c.Latest(t.Context(), tt.name, tt.minecraft); err != nil || latest != tt.want[0] {
			t.Errorf("Latest(%s, %s) = %q, %v", tt.name, tt.minecraft, latest, err)
		}
	}
	if _, err := c.Latest(t.Context(), model.LoaderQuilt, "26.1"); model.CodeOf(err) != model.CodeNoVersion {
		t.Errorf("unsupported Minecraft: %v", err)
	}
	if got, err := c.NewestWithRelease(t.Context(), model.LoaderQuilt, []string{"26.1", "1.21.1"}); err != nil || got != "1.21.1" {
		t.Errorf("NewestWithRelease = %q, %v", got, err)
	}
	if got, err := c.NewestWithRelease(t.Context(), model.LoaderQuilt, []string{"26.1"}); err != nil || got != "" {
		t.Errorf("NewestWithRelease without one = %q, %v", got, err)
	}
	none := metaClient(t, map[string]string{"/f/game": `[{"version":"1.21.1"}]`, "/f/loader": `[]`})
	if _, err := none.Latest(t.Context(), model.LoaderFabric, "1.21.1"); model.CodeOf(err) != model.CodeNoVersion {
		t.Errorf("no loader: %v", err)
	}
	for _, minecrafts := range []string{"1.21.1"} {
		if _, err := none.Latest(t.Context(), model.LoaderQuilt, minecrafts); err == nil || model.CodeOf(err) == model.CodeNoVersion {
			t.Errorf("unreachable: %v", err)
		}
		if _, err := none.NewestWithRelease(t.Context(), model.LoaderQuilt, []string{minecrafts}); err == nil {
			t.Error("unreachable list was accepted")
		}
	}
	if _, err := none.Latest(t.Context(), "rift", "1.21.1"); model.CodeOf(err) != model.CodeManifestInvalid {
		t.Errorf("unknown loader: %v", err)
	}
}
