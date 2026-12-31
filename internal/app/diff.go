package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
)

// DiffRequest compares the lock at a Git ref with the current one.
type DiffRequest struct {
	WorkDir string
	Ref     string // "" is HEAD
}

// DiffEntry is an added or removed entry.
type DiffEntry struct {
	Key     string     `json:"key"`
	Type    model.Type `json:"type"`
	Name    string     `json:"name"`
	Version string     `json:"version"`
}

// DiffUpdate is an entry whose installed file changed.
type DiffUpdate struct {
	Key  string     `json:"key"`
	Type model.Type `json:"type"`
	Name string     `json:"name"`
	From string     `json:"from"`
	To   string     `json:"to"`
}

// VersionChange is an old and a new version.
type VersionChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// DiffResult lists what changed since the ref.
type DiffResult struct {
	Ref       string         `json:"ref"`
	Minecraft *VersionChange `json:"minecraft,omitempty"`
	Loader    *VersionChange `json:"loader,omitempty"`
	// LoaderName is set with Loader; From and To differ when the pack moved to
	// another loader.
	LoaderName *VersionChange `json:"loader_name,omitempty"`
	Added      []DiffEntry    `json:"added"`
	Removed    []DiffEntry    `json:"removed"`
	Updated    []DiffUpdate   `json:"updated"`
	Markdown   string         `json:"markdown"`
}

// Diff reads the lock as committed at a ref and compares it with the one on
// disk.
func (d *Deps) Diff(ctx context.Context, q DiffRequest) (DiffResult, []model.Warning, error) {
	res := DiffResult{
		Ref: q.Ref, Minecraft: nil, Loader: nil, LoaderName: nil,
		Added: []DiffEntry{}, Removed: []DiffEntry{}, Updated: []DiffUpdate{}, Markdown: "",
	}
	if res.Ref == "" {
		res.Ref = "HEAD"
	}
	// A ref must not be read as an option, nor name a path of its own.
	if strings.HasPrefix(res.Ref, "-") || strings.ContainsAny(res.Ref, ":\x00\r\n") {
		return res, nil, usage(fmt.Sprintf("%q is not a valid ref", res.Ref), "Give a tag, branch or commit")
	}
	p, err := d.openFrom(q.WorkDir)
	if err != nil {
		return res, nil, err
	}
	old, err := lockAt(ctx, p.Dir, res.Ref)
	if err != nil {
		return res, nil, err
	}
	var warnings []model.Warning
	if s := lock.Compare(p.Lock, p.Manifest); s.Stale() {
		warnings = append(warnings, model.Warning{
			Code: model.CodeLockStale, Message: "packdex.lock does not match packdex.toml; run packdex install",
			Entries: slices.Concat(s.Added, s.Removed, s.Changed),
		})
	}
	compareLocks(&res, old, p.Lock)
	res.Markdown = changelog(res)
	return res, warnings, nil
}

// lockAt returns the lock committed at ref; nil when the ref has none.
func lockAt(ctx context.Context, dir, ref string) (*lock.Lock, error) {
	exe, err := exec.LookPath("git")
	if err != nil {
		return nil, &model.Error{Code: model.CodePlatform, Message: "git was not found", Hint: "Install Git and put it on PATH", Entries: nil, Err: err}
	}
	git := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, exe, args...) //nolint:gosec // an argument list; the ref is checked
		cmd.Dir = dir
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil && stderr.Len() > 0 {
			err = errors.New(strings.TrimSpace(stderr.String()))
		}
		return out, err
	}
	if _, err := git("rev-parse", "--git-dir"); err != nil {
		return nil, &model.Error{Code: model.CodePackNotFound, Message: "the pack is not in a Git repository", Hint: "Run git init and commit the pack", Entries: nil, Err: err}
	}
	commit, err := git("rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return nil, &model.Error{Code: model.CodeNotFound, Message: fmt.Sprintf("there is no commit %q", ref), Hint: "Commit the pack first, or name an existing tag, branch or commit", Entries: nil, Err: err}
	}
	id := strings.TrimSpace(string(commit))
	listed, err := git("ls-tree", "--name-only", id, "--", lock.Filename)
	if err != nil {
		return nil, ioError("cannot read the commit", err)
	}
	if len(bytes.TrimSpace(listed)) == 0 {
		return nil, nil
	}
	data, err := git("show", id+":./"+lock.Filename)
	if err != nil {
		return nil, ioError("cannot read packdex.lock at "+ref, err)
	}
	return lock.Parse(data)
}

func compareLocks(res *DiffResult, old, cur *lock.Lock) {
	if old == nil {
		old = &lock.Lock{Minecraft: cur.Minecraft, Loader: cur.Loader, Entries: nil}
	}
	if old.Minecraft != cur.Minecraft {
		res.Minecraft = &VersionChange{From: old.Minecraft, To: cur.Minecraft}
	}
	if old.Loader != cur.Loader {
		res.Loader = &VersionChange{From: old.Loader.Version, To: cur.Loader.Version}
		res.LoaderName = &VersionChange{From: old.Loader.Name, To: cur.Loader.Name}
	}
	entry := func(key string, e lock.Entry) DiffEntry {
		return DiffEntry{Key: key, Type: e.Type, Name: e.Name, Version: e.Version}
	}
	for _, key := range slices.Sorted(maps.Keys(cur.Entries)) {
		now := cur.Entries[key]
		was, ok := old.Entries[key]
		if !ok {
			res.Added = append(res.Added, entry(key, now))
			continue
		}
		a, b := was.File(), now.File()
		// A file learnt to be on a second platform is not an update.
		same := was.Version == now.Version && a.Filename == b.Filename && a.Size == b.Size &&
			(a.Hashes.SHA512 == b.Hashes.SHA512 || was.Source != now.Source)
		if !same {
			res.Updated = append(res.Updated, DiffUpdate{Key: key, Type: now.Type, Name: now.Name, From: was.Version, To: now.Version})
		}
	}
	for _, key := range slices.Sorted(maps.Keys(old.Entries)) {
		if _, ok := cur.Entries[key]; !ok {
			res.Removed = append(res.Removed, entry(key, old.Entries[key]))
		}
	}
}

// markdown escapes names from the platforms so that they stay text.
var markdown = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", `\<`, "#", `\#`, "\n", " ", "\r", " ")

func changelog(res DiffResult) string {
	var b strings.Builder
	line := func(format string, a ...string) {
		safe := make([]any, len(a))
		for i, s := range a {
			safe[i] = markdown.Replace(s)
		}
		fmt.Fprintf(&b, format+"\n", safe...)
	}
	line("## Changes since %s", res.Ref)
	empty := b.Len()
	if res.Minecraft != nil || res.Loader != nil {
		line("")
		if c := res.Minecraft; c != nil {
			line("- Minecraft %s -> %s", c.From, c.To)
		}
		if c := res.Loader; c != nil {
			from, to := loader.Display(res.LoaderName.From), loader.Display(res.LoaderName.To)
			if from == to {
				line("- %s %s -> %s", from, c.From, c.To)
			} else {
				line("- %s %s -> %s %s", from, c.From, to, c.To)
			}
		}
	}
	section := func(title string, entries []DiffEntry) {
		if len(entries) == 0 {
			return
		}
		line("\n### " + title + "\n")
		for _, e := range entries {
			line("- %s %s", e.Name, e.Version)
		}
	}
	section("Added", res.Added)
	section("Removed", res.Removed)
	if len(res.Updated) > 0 {
		line("\n### Updated\n")
		for _, u := range res.Updated {
			line("- %s %s -> %s", u.Name, u.From, u.To)
		}
	}
	if b.Len() == empty {
		line("\nNo changes.")
	}
	return b.String()
}
