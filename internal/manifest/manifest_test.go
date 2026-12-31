package manifest

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func example(t testing.TB) []byte {
	t.Helper()
	data, err := os.ReadFile("../../spec/examples/my-pack/packdex.toml")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseExample(t *testing.T) {
	m, err := Parse(example(t))
	if err != nil {
		t.Fatal(err)
	}
	e, kind, ok := m.Find("jei")
	if !ok || kind != model.TypeMod || e.Pin != "19.76.1.484" {
		t.Errorf("jei = %+v %v %v", e, kind, ok)
	}
	if e := m.Shaders["complementary-reimagined"]; e.StartsOn() || !e.Optional {
		t.Errorf("shader = %+v", e)
	}
	if len(m.Targets) != 2 || len(m.Prefer) != 2 {
		t.Errorf("defaults: %v %v", m.Targets, m.Prefer)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name, doc string
		code      model.Code
		want      string
	}{
		{"credentials table", header + "[credentials]\ncurseforge_api_key = \"s3cret\"\n", model.CodeManifestInvalid, "must not hold credentials"},
		{"credential in an entry", header + "[mods]\nx = { github_token = \"s3cret\" }\n", model.CodeManifestInvalid, "must not hold credentials"},
		{"unknown field has a line", header + "[mods]\nx = { pinn = \"1\" }\n", model.CodeManifestInvalid, "line 9: mods.x.pinn: unknown field"},
		{"syntax has a line", header + "[mods\n", model.CodeManifestInvalid, "line 8"},
		{"duplicate key", header + "[mods]\nx = {}\nx = {}\n", model.CodeManifestInvalid, "x"},
		{"type error", header + "[mods]\nx = { pin = 1 }\n", model.CodeManifestInvalid, "line 9"},
		{"duplicate across tables", header + "[mods]\nx = {}\n[shaders]\nx = {}\n", model.CodeManifestInvalid, "also used in [mods]"},
		{"newer format", "format = 4\nfuture = true\n", model.CodeFormatTooNew, "format 4"},
		{"accept_minecraft in format 1", "accept_minecraft = [\"1.21\"]\n" + header, model.CodeManifestInvalid, "needs format = 2"},
		{"accept_minecraft repeats the pack's", "accept_minecraft = [\"1.21.1\"]\n" + strings.Replace(header, "format = 1", "format = 2", 1), model.CodeManifestInvalid, "own version"},
		{"old minecraft", strings.Replace(header, "1.21.1", "1.20", 1), model.CodeManifestInvalid, "minecraft"},
		{"url with credentials", header + "[mods]\nx = { source = \"url\", url = \"https://u:secret@e.com/a\", sha512 = \"" + hash512 + "\" }\n", model.CodeManifestInvalid, "password"},
		{"unsafe local path", header + "[mods]\nx = { source = \"local\", path = \"jars/con.jar\" }\n", model.CodeUnsafePath, "reserved"},
		{"invalid utf-8", header + "#\xff\n", model.CodeManifestInvalid, "UTF-8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.doc))
			var e *model.Error
			if !errors.As(err, &e) || e.Code != tt.code || !strings.Contains(e.Message, tt.want) || e.Hint == "" {
				t.Fatalf("got %v", err)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("leaks a credential: %v", err)
			}
		})
	}
}

func entry(mutate func(*Entry)) Entry {
	var e Entry
	mutate(&e)
	return e
}

func pin(v string) Entry { return entry(func(e *Entry) { e.Pin = v }) }

func TestSetEntry(t *testing.T) {
	const mods = header + "\n[mods]\n"
	const tail = "\n[shaders]\ns = {}\n"
	tests := []struct {
		name, in string
		key      string
		e        Entry
		want     string
	}{
		{"replace keeps comment", mods + "a   =   { pin = \"1\" }   # why\nb = {}\n", "a", pin("2"), mods + "a   =   { pin = \"2\" }   # why\nb = {}\n"},
		{"same is untouched", mods + "a = {pin='1'} # c\n", "a", pin("1"), mods + "a = {pin='1'} # c\n"},
		{"add at end of table", mods + "a = {}\n\n# about shaders" + tail, "b", pin("1"), mods + "a = {}\nb = { pin = \"1\" }\n\n# about shaders" + tail},
		{"add to empty table", mods + tail, "b", Entry{}, mods + "b = {}\n" + tail},
		{"add keeps indent", mods + "  a = {}\n", "b", Entry{}, mods + "  a = {}\n  b = {}\n"},
		{"add without final newline", mods + "a = {} # c", "b", Entry{}, mods + "a = {} # c\nb = {}"},
		{"add after multi-line value", mods + "a = { ignore_dependencies = [\n \"z\",\n] } # c\n", "b", Entry{}, mods + "a = { ignore_dependencies = [\n \"z\",\n] } # c\nb = {}\n"},
		{"missing table", header, "b", Entry{}, header + "\n[mods]\nb = {}\n"},
		{"missing table, no final newline", strings.TrimSuffix(header, "\n"), "b", Entry{}, header + "\n[mods]\nb = {}\n"},
		{"sub-tables only", header + "[mods.a]\npin = \"1\"\n", "b", Entry{}, header + "[mods.a]\npin = \"1\"\n\n[mods]\nb = {}\n"},
		{"dotted root table", "mods.a = {}\n" + header, "b", Entry{}, "mods.a = {}\nmods.b = {}\n" + header},
		{"inline outer table replace", "mods = { a = {}, c = {} }\n" + header, "a", pin("1"), "mods = { a = { pin = \"1\" }, c = {} }\n" + header},
		{"sub-table replace and add", header + "[mods.a] # h\n# keep\npin = '1' # p\n\n# next\n[mods.c]\n", "a", entry(func(e *Entry) { e.Pin, e.Channel = "2", model.ChannelBeta }),
			header + "[mods.a] # h\n# keep\npin = \"2\" # p\nchannel = \"beta\"\n\n# next\n[mods.c]\n"},
		{"sub-table remove field", header + "[mods.a]\npin = \"1\"\nside = \"client\"\n", "a", pin("1"), header + "[mods.a]\npin = \"1\"\n"},
		{"sub-table first field", header + "[mods.a]\n", "a", pin("1"), header + "[mods.a]\npin = \"1\"\n"},
		{"dotted fields", mods + "a.pin = \"1\"\n", "a", entry(func(e *Entry) { e.Pin, e.Side = "1", model.SideClient }), mods + "a.pin = \"1\"\na.side = \"client\"\n"},
		{"dotted fields emptied", mods + "a.pin = \"1\"\nb = {}\n", "a", Entry{}, mods + "a = {}\nb = {}\n"},
		{"dotted field swapped", mods + "a.pin = \"1\"", "a", entry(func(e *Entry) { e.Channel = model.ChannelAlpha }), mods + "a.channel = \"alpha\""},
		{"quoted key", mods + "\"a\" = {}\n", "a", pin("1"), mods + "\"a\" = { pin = \"1\" }\n"},
		{"integer curseforge and escapes", mods, "a", entry(func(e *Entry) { e.CurseForge, e.Pin = "238222", "\"q\\\n\x01" }), mods + "a = { curseforge = 238222, pin = \"\\\"q\\\\\\n\\u0001\" }\n"},
	}
	for _, tt := range tests {
		for _, eol := range []string{"\n", "\r\n"} {
			t.Run(tt.name+strings.Repeat(" crlf", len(eol)-1), func(t *testing.T) {
				crlf := func(s string) string { return strings.ReplaceAll(s, "\n", eol) }
				in := []byte(crlf(tt.in))
				got, err := SetEntry(in, model.TypeMod, tt.key, tt.e)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != crlf(tt.want) {
					t.Errorf("got %q\nwant %q", got, crlf(tt.want))
				}
				if string(in) != crlf(tt.in) {
					t.Error("input was modified")
				}
			})
		}
	}
}

func TestDeleteEntry(t *testing.T) {
	const mods = header + "[mods]\n"
	tests := []struct{ name, in, want string }{
		{"line with comment", mods + "# above\na = {} # gone\nb = {} # stays\n", mods + "# above\nb = {} # stays\n"},
		{"last line without newline", mods + "b = {}\na = {}", mods + "b = {}"},
		{"multi-line value", mods + "a = { ignore_dependencies = [\n \"z\",\n] }\nb = {}\n", mods + "b = {}\n"},
		{"sub-table", header + "[mods.a]\npin = \"1\"\n# stays\nside = \"both\"\n[mods.b]\n", header + "# stays\n[mods.b]\n"},
		{"dotted", mods + "a.pin = \"1\"\nb = {}\na.side = \"both\"\n", mods + "b = {}\n"},
		{"root dotted", "mods.a = {}\n" + header, header},
	}
	for _, tt := range tests {
		for _, eol := range []string{"\n", "\r\n"} {
			t.Run(tt.name+strings.Repeat(" crlf", len(eol)-1), func(t *testing.T) {
				crlf := func(s string) string { return strings.ReplaceAll(s, "\n", eol) }
				got, err := DeleteEntry([]byte(crlf(tt.in)), model.TypeMod, "a")
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != crlf(tt.want) {
					t.Errorf("got %q\nwant %q", got, crlf(tt.want))
				}
			})
		}
	}
}

func TestEditErrors(t *testing.T) {
	inline := []byte("mods = { a = {} }\n" + header)
	multi := []byte(header + "[mods]\na = { # why\n pin = \"1\" }\n")
	plain := []byte(header + "[mods]\na = {}\n")
	cases := []struct {
		name string
		err  error
		code model.Code
		hint string
	}{
		{"add to inline table", second(SetEntry(inline, model.TypeMod, "b", pin("1"))), model.CodeManifestInvalid, `b = { pin = "1" }`},
		{"delete from inline table", second(DeleteEntry(inline, model.TypeMod, "a")), model.CodeManifestInvalid, "Remove a from [mods]"},
		{"comment inside value", second(SetEntry(multi, model.TypeMod, "a", pin("2"))), model.CodeManifestInvalid, `a = { pin = "2" }`},
		{"delete missing", second(DeleteEntry(plain, model.TypeMod, "b")), model.CodeNotFound, ""},
		{"key in other table", second(SetEntry(plain, model.TypeShader, "a", Entry{})), model.CodeManifestInvalid, ""},
		{"bad key", second(SetEntry(plain, model.TypeMod, "A", Entry{})), model.CodeManifestInvalid, ""},
		{"bad entry", second(SetEntry(plain, model.TypeMod, "b", entry(func(e *Entry) { e.Source = model.GitHub }))), model.CodeManifestInvalid, ""},
		{"bad manifest", second(SetEntry([]byte("x"), model.TypeMod, "b", Entry{})), model.CodeManifestInvalid, ""},
		{"bad manifest delete", second(DeleteEntry([]byte("x"), model.TypeMod, "b")), model.CodeManifestInvalid, ""},
	}
	for _, tt := range cases {
		var e *model.Error
		if !errors.As(tt.err, &e) || e.Code != tt.code || !strings.Contains(e.Hint, tt.hint) {
			t.Errorf("%s: %v (hint %q)", tt.name, tt.err, hintOf(e))
		}
	}
}

func second(_ []byte, err error) error { return err }

func hintOf(e *model.Error) string {
	if e == nil {
		return ""
	}
	return e.Hint
}

func TestRender(t *testing.T) {
	want, err := Parse(example(t))
	if err != nil {
		t.Fatal(err)
	}
	want.Prefer = []model.Source{model.CurseForge}
	out, err := Render(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(out)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("round trip: %v\n%s", err, out)
	}
	if _, err := Render(&Manifest{}); err == nil {
		t.Error("rendered an empty manifest")
	}
}

func TestRequestEqual(t *testing.T) {
	a := Request{IgnoreDependencies: []string{"a", "b"}}
	b := Request{Channel: model.ChannelRelease, IgnoreDependencies: []string{"b", "a"}}
	if !a.Equal(b) || a.Equal(Request{}) || (Request{}).Equal(Request{Source: model.Modrinth}) {
		t.Error("wrong equality")
	}
}

// FuzzEdit checks that no edit panics, loses a comment outside the entry, or
// produces a manifest that does not parse.
func FuzzEdit(f *testing.F) {
	for _, body := range []string{
		"[mods]\na = {}\n", "[mods]\n# c\na = { pin = \"1\" } # d", "[mods.a]\npin = '1'\n# e\n", "mods.a.pin = \"1\"\n",
		"mods = {a={}}\n", "[mods]\r\na.side = \"both\"\r\n", "[ mods . \"a\" ]\n[shaders]\n", "[shaders]\ns = {}\n[mods.b]\n",
	} {
		f.Add(body, "a", "2", true)
		f.Add(body, "new", "", false)
	}
	java := strings.TrimPrefix(strings.Replace(header, "format = 1", "format = 3", 1), "format")
	f.Add("[java]\n# c\nclient.memory = \"2G\" # d\n", "a", "", false)
	f.Add("format"+java+"[java.client]\nflags = [\n# c\n]\n", "a", "", true)
	f.Fuzz(func(t *testing.T, body, key, version string, root bool) {
		doc := header + body
		if root && !strings.HasPrefix(body, "[") {
			doc = body + header
		}
		for _, out := range [][]byte{
			first(SetEntry([]byte(doc), model.TypeMod, key, pin(version))),
			first(DeleteEntry([]byte(doc), model.TypeMod, key)),
			first(SetJava([]byte(doc), model.SideClient, model.JavaSettings{Memory: 1024, Flags: []string{}})),
			first(SetJava([]byte(doc), model.SideClient, model.JavaSettings{})),
		} {
			if out == nil {
				continue
			}
			if _, err := Parse(out); err != nil {
				t.Fatalf("%q became invalid %q: %v", doc, out, err)
			}
			for _, line := range strings.Split(doc, "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "#") && !strings.Contains(string(out), line) {
					t.Fatalf("lost comment %q from %q: %q", line, doc, out)
				}
			}
		}
	})
}

func first(out []byte, _ error) []byte { return out }

func TestServerModsOnClient(t *testing.T) {
	m, err := Parse([]byte(header))
	if err != nil || m.ServerModsOnClient {
		t.Fatalf("default: %v, %v", m, err)
	}
	m, err = Parse([]byte("server_mods_on_client = true\n" + header))
	if err != nil || !m.ServerModsOnClient {
		t.Fatalf("set: %v, %v", m, err)
	}
	out, err := Render(m)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Parse(out); err != nil || !again.ServerModsOnClient {
		t.Fatalf("rendered: %s, %v", out, err)
	}
}

func TestAcceptMinecraftSurvivesEditing(t *testing.T) {
	src := strings.Replace(header, "format = 1", "format = 2\naccept_minecraft = [\"1.21\", \"1.20\"] # close enough", 1) + "[mods]\n"
	out, err := SetEntry([]byte(src), model.TypeMod, "x", Entry{})
	if err != nil || string(out) != src+"x = {}\n" {
		t.Fatalf("%v\n%s", err, out)
	}
	m, err := Parse(out)
	if err != nil || m.Format != FormatAccept || len(m.AcceptMinecraft) != 2 {
		t.Fatalf("%+v, %v", m, err)
	}
	for _, format := range []int{0, FormatAccept} {
		m.Format = format
		again, err := Render(m)
		if err != nil || !strings.Contains(string(again), "format = 2\n") || !strings.Contains(string(again), `accept_minecraft = ["1.21", "1.20"]`) {
			t.Fatalf("%v\n%s", err, again)
		}
	}
}

func TestSetVersions(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{
			"tables and comments",
			"format = 1 # f\nname = \"P\"\nversion = \"1\" # the pack's\nminecraft = \"1.21.1\" # mc\n[loader] # l\nname = \"neoforge\"\nversion   = '21.1.1' # lv\n[mods]\nversion = { pin = \"1\" }\n",
			"format = 1 # f\nname = \"P\"\nversion = \"1\" # the pack's\nminecraft = \"1.21.4\" # mc\n[loader] # l\nname = \"neoforge\"\nversion   = \"21.4.9\" # lv\n[mods]\nversion = { pin = \"1\" }\n",
		},
		{
			"inline loader and the only accepted version",
			"format = 2\nname = \"P\"\nversion = \"1\"\naccept_minecraft = [\"1.21.4\"]\nminecraft = \"1.21.1\"\nloader = { name = \"neoforge\", version = \"21.1.1\" }\n",
			"format = 2\nname = \"P\"\nversion = \"1\"\nminecraft = \"1.21.4\"\nloader = { name = \"neoforge\", version = \"21.4.9\" }\n",
		},
		{
			"one of several accepted versions",
			"format = 2\nname = \"P\"\nversion = \"1\"\nminecraft = \"1.21.1\"\naccept_minecraft = [\"1.21\", \"1.21.4\"] # a\n[loader]\nname = \"neoforge\"\nversion = \"21.1.1\"\n",
			"format = 2\nname = \"P\"\nversion = \"1\"\nminecraft = \"1.21.4\"\naccept_minecraft = [\"1.21\"] # a\n[loader]\nname = \"neoforge\"\nversion = \"21.4.9\"\n",
		},
	}
	for _, tt := range tests {
		if out, err := SetVersions([]byte(tt.src), "1.21.4", "21.4.9"); err != nil || string(out) != tt.want {
			t.Errorf("%s: %v\n%s", tt.name, err, out)
		}
	}
	for _, bad := range [][2]string{{"1.21.4", "21.1.1"}, {"latest", "21.4.9"}} {
		if _, err := SetVersions([]byte(header), bad[0], bad[1]); model.CodeOf(err) != model.CodeManifestInvalid {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if _, err := SetVersions([]byte("{"), "1.21.4", "21.4.9"); err == nil {
		t.Error("accepted a broken file")
	}
}

func TestSetPack(t *testing.T) {
	str := func(s string) *string { return &s }
	tests := []struct {
		name, src string
		fields    PackFields
		want      string
	}{
		{
			"all three, comments stay",
			"format = 1 # f\nname = 'P' # n\nversion = \"1\" # v\nsummary = \"old\" # s\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.1\"\n",
			PackFields{Name: str("Q \"quoted\""), Version: str("2.0"), Summary: str("new")},
			"format = 1 # f\nname = \"Q \\\"quoted\\\"\" # n\nversion = \"2.0\" # v\nsummary = \"new\" # s\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.1\"\n",
		},
		{
			"a summary is added after the version",
			"format = 1\nname = \"P\"\nversion = \"1\" # v\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.1\"\n",
			PackFields{Summary: str("hello")},
			"format = 1\nname = \"P\"\nversion = \"1\" # v\nsummary = \"hello\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.1\"\n",
		},
		{
			"an empty summary takes the line out",
			"format = 1\nname = \"P\"\nversion = \"1\"\nsummary = \"x\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.1\"\n",
			PackFields{Summary: str("")},
			"format = 1\nname = \"P\"\nversion = \"1\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.1\"\n",
		},
		{
			"the other tables keep their own name and version keys",
			"format = 1\nname = \"P\"\nversion = \"1\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.1\"\n[mods]\nversion = { pin = \"1\" }\n",
			PackFields{Version: str("2")},
			"format = 1\nname = \"P\"\nversion = \"2\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.1\"\n[mods]\nversion = { pin = \"1\" }\n",
		},
		{"nothing to change", header, PackFields{}, header},
	}
	for _, tt := range tests {
		out, err := SetPack([]byte(tt.src), tt.fields)
		if err != nil || string(out) != tt.want {
			t.Errorf("%s: %v\n%s", tt.name, err, out)
		}
	}
	for name, f := range map[string]PackFields{
		"empty name":    {Name: str("")},
		"empty version": {Version: str("")},
		"long summary":  {Summary: str(strings.Repeat("x", 257))},
	} {
		if _, err := SetPack([]byte(header), f); model.CodeOf(err) != model.CodeManifestInvalid {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := SetPack([]byte("{"), PackFields{}); err == nil {
		t.Error("accepted a broken file")
	}
}
