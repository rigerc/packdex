// Command paircheck measures how often size pairing (SPEC section 5.3) picks
// the right CurseForge file (PLAN task 0.1). It samples less popular NeoForge
// 1.21.1 mods on Modrinth, finds each on CurseForge through ModDex, pairs the
// newest file by size and checks the answer against CurseForge's sha1.
//
// It calls the live services and needs CURSEFORGE_API_KEY:
//
//	go run ./scripts/paircheck [-n 200] [-offset 1000]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"strconv"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/catalog/moddex"
	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/platform/curseforge"
	"github.com/rigerc/packdex/internal/platform/modrinth"
	"github.com/rigerc/packdex/internal/resolve"
)

const (
	minecraft = "1.21.1"
	userAgent = "packdex/paircheck"
	pageSize  = 100
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdout)
	stop()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "paircheck:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	flags := flag.NewFlagSet("paircheck", flag.ContinueOnError)
	n := flags.Int("n", 200, "number of mods to compare")
	offset := flags.Int("offset", 1000, "skip this many of the most downloaded mods")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *n <= 0 || *offset < 0 {
		return errors.New("-n must be positive and -offset not negative")
	}
	key := getenv("CURSEFORGE_API_KEY")
	if key == "" {
		return errors.New("CURSEFORGE_API_KEY is not set; this check needs your own CurseForge API key")
	}
	client := func(perMinute int) *httpx.Client {
		return httpx.New(httpx.Options{
			UserAgent: userAgent, Timeout: 0, Retries: 3, MaxRetryAfter: 0,
			PerMinute: perMinute, CacheDir: "", Transport: nil, Sleep: nil, Now: nil,
		})
	}
	web := client(120)
	dex := moddex.New(client(30), "", getenv("MODDEX_TOKEN"))
	dex.Version = "paircheck"
	s := services{
		modrinth:   modrinth.New(client(120), "", ""),
		curseforge: curseforge.New(client(120), "", key),
		lookup:     dex,
		page: func(ctx context.Context, offset int) ([]string, error) {
			return searchPage(ctx, web, offset)
		},
	}
	t, err := s.check(ctx, *n, *offset, out)
	t.print(out)
	return err
}

// searchPage lists project IDs of NeoForge mods, most downloaded first. The
// platform interface has no offset, which reaching the long tail needs.
func searchPage(ctx context.Context, web *httpx.Client, offset int) ([]string, error) {
	q := url.Values{
		"facets": {`[["project_type:mod"],["categories:neoforge"],["versions:` + minecraft + `"]]`},
		"index":  {"downloads"},
		"offset": {strconv.Itoa(offset)},
		"limit":  {strconv.Itoa(pageSize)},
	}
	type result struct {
		Hits []struct {
			ProjectID string `json:"project_id"`
		} `json:"hits"`
	}
	res, err := httpx.DoJSON[result](ctx, web, httpx.Request{
		Method: "", URL: "https://api.modrinth.com/v2/search?" + q.Encode(),
		Header: nil, Body: nil, Credential: nil, MaxBytes: 0,
	})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(res.Hits))
	for i, h := range res.Hits {
		ids[i] = h.ProjectID
	}
	return ids, nil
}

type releaser interface {
	Releases(ctx context.Context, id string, f platform.Filter) ([]platform.Release, error)
}

type looker interface {
	Lookup(ctx context.Context, ref catalog.Ref) (catalog.Identity, error)
}

type services struct {
	modrinth   releaser
	curseforge releaser
	lookup     looker
	page       func(ctx context.Context, offset int) ([]string, error)
}

type tally struct {
	correct, wrong, pending, none int
	skipped, failed               int
}

func (t tally) compared() int { return t.correct + t.wrong + t.pending + t.none }

func (t tally) print(out io.Writer) {
	_, _ = fmt.Fprintf(out, "compared %d\ncorrect  %d\nwrong    %d\npending  %d\nnone     %d\nskipped  %d (not on both platforms)\nfailed   %d (request errors)\n",
		t.compared(), t.correct, t.wrong, t.pending, t.none, t.skipped, t.failed)
}

func (s services) check(ctx context.Context, n, offset int, out io.Writer) (tally, error) {
	var t tally
	for t.compared() < n {
		ids, err := s.page(ctx, offset)
		if err != nil {
			return t, fmt.Errorf("modrinth search: %w", err)
		}
		if len(ids) == 0 {
			return t, nil
		}
		offset += len(ids)
		for _, id := range ids {
			if t.compared() >= n {
				break
			}
			s.one(ctx, id, &t, out)
			if err := ctx.Err(); err != nil {
				return t, err
			}
		}
	}
	return t, nil
}

// one compares a single project and counts the outcome.
func (s services) one(ctx context.Context, id string, t *tally, out io.Writer) {
	fail := func(err error) {
		t.failed++
		_, _ = fmt.Fprintf(out, "%s: %v\n", id, err)
	}
	identity, err := s.lookup.Lookup(ctx, catalog.Ref{Source: model.Modrinth, Value: id, Type: model.TypeMod})
	switch {
	case model.CodeOf(err) == model.CodeNotFound:
		t.skipped++
		return
	case err != nil:
		fail(err)
		return
	case identity.CurseForgeID == "":
		t.skipped++
		return
	}
	filter := resolve.FilterFor(model.TypeMod, minecraft, model.LoaderNeoForge)
	ours, err := s.modrinth.Releases(ctx, id, filter)
	if err != nil {
		fail(err)
		return
	}
	theirs, err := s.curseforge.Releases(ctx, identity.CurseForgeID, filter)
	if err != nil {
		fail(err)
		return
	}
	if len(ours) == 0 {
		t.skipped++
		return
	}
	newest := ours[0] // Releases is newest first
	cs := catalog.Candidates{Items: make([]catalog.Candidate, len(theirs)), Complete: true}
	for i, r := range theirs {
		cs.Items[i] = catalog.Candidate{File: r.File, Version: r.Version, Published: r.Published}
	}
	pairing, match := resolve.PairBySize(newest.File, newest.Version, newest.Published, cs, minecraft, model.LoaderNeoForge)
	switch {
	case pairing == model.PairPending:
		t.pending++
	case match == nil:
		t.none++
	case match.File.Hashes.SHA1 != "" && match.File.Hashes.SHA1 == newest.File.Hashes.SHA1:
		t.correct++
	default:
		t.wrong++
		_, _ = fmt.Fprintf(out, "wrong: %s %s paired with %s\n", id, newest.File.Filename, match.File.Filename)
	}
}
