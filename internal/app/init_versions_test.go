package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/userconfig"
)

// TestMinecraftVersions walks Mojang's manifest the way the init pick shows
// it: releases from 1.20.1 on, newest first, nothing else.
func TestMinecraftVersions(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "version_manifest_v2.json") && r.URL.Path != "/" {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write([]byte(`{"versions":[
			{"id":"26.1.2","type":"release"},
			{"id":"1.21.4","type":"release"},
			{"id":"1.21.1","type":"release"},
			{"id":"25w14craftmine","type":"snapshot"},
			{"id":"1.20.1","type":"release"},
			{"id":"1.20","type":"release"},
			{"id":"1.19.4","type":"release"},
			{"id":"1.21.1-rc1","type":"old_beta"}
		]}`))
	}))
	t.Cleanup(server.Close)
	d := testDeps(t, server.URL)
	got, err := d.MinecraftVersions(context.Background())
	if err != nil {
		t.Fatalf("MinecraftVersions: %v", err)
	}
	want := []string{"26.1.2", "1.21.4", "1.21.1", "1.20.1"}
	if !slices.Equal(got, want) {
		t.Fatalf("MinecraftVersions = %v, want %v", got, want)
	}
}

// TestMinecraftVersionsUnavailable: an unreachable list is no error of the
// command; the ask falls back to text.
func TestMinecraftVersionsUnavailable(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	d := testDeps(t, server.URL)
	if got, err := d.MinecraftVersions(context.Background()); err == nil || len(got) != 0 {
		t.Fatalf("MinecraftVersions = %v, %v", got, err)
	}
}

// testDeps builds Deps in front of a fake Mojang.
func testDeps(t *testing.T, mojang string) *Deps {
	t.Helper()
	path := ""
	cfg, err := userconfig.Load(path, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDeps("test", cfg, "", Endpoints{Mojang: mojang})
	if err != nil {
		t.Fatal(err)
	}
	return d
}
