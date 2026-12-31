package install

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"testing"

	"github.com/rigerc/packdex/internal/gameopts"
	"github.com/rigerc/packdex/internal/model"
)

const (
	optionsV1 = "version:1\ngui:3\n"
	optionsV2 = "version:1\ngui:4\nkey_new:x:CONTROL\n"
	// played is what the game makes of optionsV1.
	played = "version:1\ngui:3\nfov:0.5\n"
	merged = played + "key_new:x:CONTROL\n"
)

func clientOptions(t *testing.T, dir, content string) Options {
	t.Helper()
	files := map[string]string{"common/other": "o"}
	if content != "" {
		files["common/options.txt"] = content
	}
	opts, _ := options(t, dir, pack{mods: nil, files: files})
	opts.Wanted.Side = model.SideClient
	return opts
}

func installOptions(t *testing.T, dir, content string) Result {
	t.Helper()
	res, err := Install(context.Background(), clientOptions(t, dir, content))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestOptionsTable(t *testing.T) {
	tests := []struct {
		name       string
		disk, next string // "" is absent
		overwrite  bool
		want       string
		op         Op
		warnings   int
	}{
		{"deleted to start over", "", optionsV1, false, optionsV1, OpWrite, 0},
		{"same pack", played, optionsV1, false, played, OpLeave, 0},
		{"pack adds a setting", played, optionsV2, false, merged, OpMerge, 0},
		{"pack changes a setting", played, "version:1\ngui:5\n", false, played, OpLeave, 0},
		{"never started", optionsV1, optionsV2, false, optionsV2, OpReplace, 0},
		{"overwrite", played, optionsV2, true, optionsV2, OpBackup, 1},
		{"no longer in the pack", played, "", false, played, OpForget, 0},
		{"no version", "", "key_new:x\n", false, "key_new:x\n", OpWrite, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			installOptions(t, dir, optionsV1)
			if tc.disk == "" {
				removeIn(t, dir, gameopts.Filename)
			} else {
				put(t, dir, map[string]string{gameopts.Filename: tc.disk})
			}
			opts := clientOptions(t, dir, tc.next)
			opts.Wanted.Overwrite, opts.DryRun = tc.overwrite, true
			before := tree(t, dir)
			dry, err := Install(context.Background(), opts)
			if err != nil || !maps.Equal(tree(t, dir), before) {
				t.Fatalf("dry run: %v, or it wrote", err)
			}
			opts.DryRun = false
			res, err := Install(context.Background(), opts)
			if err != nil {
				t.Fatal(err)
			}
			if got := game(t, dir); got[gameopts.Filename] != tc.want || len(got) != 2 {
				t.Errorf("game = %q", got)
			}
			if len(res.Warnings) != tc.warnings || dry.Changed != res.Changed {
				t.Errorf("changed %v, dry %v, warnings %v", res.Changed, dry.Changed, res.Warnings)
			}
			for i, a := range res.Actions {
				if isOptions(a.Path) && (a.Op != tc.op || dry.Actions[i].Op != tc.op) {
					t.Errorf("op %s, dry %s, want %s", a.Op, dry.Actions[i].Op, tc.op)
				}
			}
			if tc.op == OpMerge && tree(t, dir)[".packdex/backup/20260102-030405/options.txt"] != played {
				t.Error("no backup of the merged file")
			}
			if again, err := Install(context.Background(), opts); err != nil || !tc.overwrite && again.Changed {
				t.Errorf("a second install: %v, changed %v", err, again.Changed)
			}
		})
	}
}

func TestOptionsMergeIntoAnExistingInstance(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, map[string]string{gameopts.Filename: played})
	installOptions(t, dir, optionsV2)
	if got := game(t, dir)[gameopts.Filename]; got != merged {
		t.Fatalf("options = %q", got)
	}
}

func TestOptionsOnAServerAreAnOrdinaryFile(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, map[string]string{gameopts.Filename: played})
	mustInstall(t, dir, pack{mods: nil, files: map[string]string{"common/options.txt": optionsV2}})
	if got := game(t, dir); got[gameopts.Filename] != played || got["options.txt.new"] != optionsV2 {
		t.Fatalf("game = %v", got)
	}
}

func TestOptionsMergeSurvivesAKillAtEveryStep(t *testing.T) {
	for kill := 0; ; kill++ {
		dir := t.TempDir()
		installOptions(t, dir, optionsV1)
		put(t, dir, map[string]string{gameopts.Filename: played})
		opts := clientOptions(t, dir, optionsV2)
		step := 0
		opts.hook = func(string) error {
			step++
			if step > kill {
				return errors.New("killed at " + strconv.Itoa(kill))
			}
			return nil
		}
		_, err := Install(context.Background(), opts)
		installOptions(t, dir, optionsV2)
		if got := game(t, dir); got[gameopts.Filename] != merged || len(got) != 2 {
			t.Fatalf("killed at step %d: %q", kill, got)
		}
		if err == nil {
			if kill == 0 {
				t.Fatal("no step ran")
			}
			return
		}
	}
}

func TestCaptureOptions(t *testing.T) {
	dir := t.TempDir()
	opts := clientOptions(t, dir, "")
	if _, err := Install(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	state, _, err := ReadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, map[string]string{gameopts.Filename: played + "lastServer:secret\n"})
	capture := func(paths, patterns []string) CaptureResult {
		res, err := Capture(CaptureOptions{GameDir: dir, PackDir: opts.PackDir, State: state, Paths: paths, Options: patterns})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	in := func() string { return tree(t, opts.PackDir)["files/client/options.txt"] }
	one := []string{gameopts.Filename}
	if res := capture(one, []string{"g*"}); len(res.Files) != 1 || res.Files[0].Status != CaptureNew || in() != optionsV1 {
		t.Fatalf("limited: %+v, %q", res, in())
	}
	// The game has more settings than the pack wants, which is no difference.
	if res := capture(nil, nil); len(res.Files) != 0 {
		t.Fatalf("listed: %+v", res)
	}
	removeIn(t, opts.PackDir, "files/client/options.txt")
	if capture(one, nil); in() != played {
		t.Fatalf("all: %q", in())
	}
}
