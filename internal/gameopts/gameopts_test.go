package gameopts

import (
	"bytes"
	"slices"
	"testing"
)

func TestMerge(t *testing.T) {
	tests := []struct{ name, player, pack, want string }{
		{"adds what is missing", "version:1\nfov:0.5\n", "version:1\nfov:1.0\ngui:3\nkey_a:x:CONTROL\n", "version:1\nfov:0.5\ngui:3\nkey_a:x:CONTROL\n"},
		{"nothing missing", "version:1\nfov:0.5", "version:2\nfov:1.0", "version:1\nfov:0.5"},
		{"CRLF and no last line end", "version:1\r\nfov:0.5", "version:1\ngui:3\n", "version:1\r\nfov:0.5\r\ngui:3\r\n"},
		{"pack has CRLF", "version:1\n", "version:1\r\ngui:3\r\n", "version:1\ngui:3\n"},
		{"other version", "version:1\n", "version:2\ngui:3\nkey_a:x\n", "version:1\nkey_a:x\n"},
		{"player has no version", "fov:0.5\n", "version:2\nkey_a:x\n", "fov:0.5\nversion:2\nkey_a:x\n"},
		{"no version at all", "fov:0.5\n", "gui:3\nkey_a:x\n", "fov:0.5\ngui:3\n"},
		{"the last of two counts, once", "version:1\n", "version:1\ngui:3\ngui:4\n", "version:1\ngui:4\n"},
		{"empty value and junk", "version:1\nlastServer:\n", "version:1\nlastServer:x\njunk\n\n", "version:1\nlastServer:\n"},
		{"empty player file", "", "version:1\ngui:3\n", "version:1\ngui:3\n"},
		{"UTF-16", "v\x00:\x001\x00", "version:1\ngui:3\n", "v\x00:\x001\x00"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(Merge([]byte(tc.player), []byte(tc.pack))); got != tc.want {
				t.Errorf("got %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestNoVersion(t *testing.T) {
	for data, want := range map[string]bool{
		"key_a:x\n": true, "version:1\nkey_a:x\n": false, "gui:3\n": false, "": false,
	} {
		if NoVersion([]byte(data)) != want {
			t.Errorf("%q: want %v", data, want)
		}
	}
}

func TestCapture(t *testing.T) {
	const game = "version:2\ngui:3\nlastServer:secret\nkey_a/b:x\nkey_c:y\n"
	tests := []struct {
		name, pack string
		none       bool
		patterns   []string
		want       string
		changed    bool
		unmatched  []string
	}{
		{"no file", "", true, nil, "version:2\ngui:3\nkey_a/b:x\nkey_c:y\n", true, nil},
		{"no file, limited", "", true, []string{"key_*"}, "version:2\nkey_a/b:x\nkey_c:y\n", true, nil},
		{"refresh keeps the choice", "version:1\nkey_c:z\ngone:1\n", false, nil, "version:2\nkey_c:y\ngone:1\n", true, nil},
		{"only the version differs", "version:1\nkey_c:y\n", false, nil, "version:2\nkey_c:y\n", false, nil},
		{"add a key", "version:2\nkey_c:y\n", false, []string{"gui"}, "version:2\nkey_c:y\ngui:3\n", true, nil},
		{"already there", "version:2\ngui:3\n", false, []string{"gui"}, "version:2\ngui:3\n", false, nil},
		{"missing version", "key_c:y\n", false, nil, "version:2\nkey_c:y\n", true, nil},
		{"private and unknown", "version:2\n", false, []string{"last*", "nope"}, "version:2\n", false, []string{"last*", "nope"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pack := []byte(tc.pack)
			if tc.none {
				pack = nil
			}
			got, err := Capture([]byte(game), pack, tc.patterns)
			if err != nil || string(got.Content) != tc.want || got.Changed != tc.changed || !slices.Equal(got.Unmatched, tc.unmatched) {
				t.Errorf("got %q %+v %v", got.Content, got, err)
			}
		})
	}
	if _, err := Capture([]byte(game), nil, []string{"["}); err == nil {
		t.Error("a bad pattern is accepted")
	}
	if CheckPattern("[") == nil || CheckPattern("key_*") != nil {
		t.Error("CheckPattern")
	}
}

func TestSplit(t *testing.T) {
	settings, bindings := Split([]byte("version:1\r\nkey_a:x:SHIFT\r\ngui:3"))
	if string(settings) != "version:1\ngui:3\n" || string(bindings) != "key_a:x:SHIFT\n" {
		t.Errorf("%q %q", settings, bindings)
	}
}

func FuzzMerge(f *testing.F) {
	f.Add([]byte("version:1\r\nfov:0.5"), []byte("version:1\ngui:3\nkey_a:x\n"))
	f.Add([]byte("a"), []byte("key_a:x\nversion:2"))
	f.Fuzz(func(t *testing.T, player, pack []byte) {
		got := Merge(player, pack)
		if !bytes.HasPrefix(got, player) {
			t.Fatalf("the player's bytes changed: %q to %q", player, got)
		}
		if again := Merge(got, pack); !bytes.Equal(again, got) {
			t.Fatalf("a second merge adds more: %q to %q", got, again)
		}
		if NoVersion(got) && !NoVersion(player) {
			t.Fatalf("the merge broke %q: %q", player, got)
		}
	})
}
