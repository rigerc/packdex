package manifest

import (
	"errors"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestSetJava(t *testing.T) {
	three := strings.Replace(header, "format = 1", "format = 3", 1)
	set := func(memory, minMemory int, flags ...string) model.JavaSettings {
		return model.JavaSettings{Memory: memory, MinMemory: minMemory, Flags: flags}
	}
	none := model.JavaSettings{Memory: 0, MinMemory: 0, Flags: []string{}}
	tests := []struct {
		name, in string
		side     model.Side
		s        model.JavaSettings
		want     string
	}{
		{"first settings raise the format", "# top\n" + strings.Replace(header, "format = 1", "format   = 1 # f", 1) + "[mods]\n# mine\na = {} # why\n", model.SideClient, set(10240, 512, "-XX:+UseZGC", "-XX:A=1m"),
			"# top\n" + strings.Replace(header, "format = 1", "format   = 3 # f", 1) + "[mods]\n# mine\na = {} # why\n\n[java.client]\nmemory = \"10G\"\nmin_memory = \"512M\"\nflags = [\"-XX:+UseZGC\", \"-XX:A=1m\"]\n"},
		{"format 2 too", strings.Replace(header, "format = 1", "format = 2\naccept_minecraft = [\"1.21\"] # a", 1), model.SideServer, set(1024, 0),
			strings.Replace(header, "format = 1", "format = 3\naccept_minecraft = [\"1.21\"] # a", 1) + "\n[java.server]\nmemory = \"1G\"\n"},
		{"changes one field", three + "[java.client] # h\n# keep\nmemory   = '4096m' # m\nmin_memory = \"1g\" # n\n\n# next\n[mods]\n", model.SideClient, set(4096, 2048),
			three + "[java.client] # h\n# keep\nmemory   = '4096m' # m\nmin_memory = \"2G\" # n\n\n# next\n[mods]\n"},
		{"adds and removes a field", three + "[java.client]\nmemory = \"4G\"\n[mods]\n", model.SideClient, none, three + "[java.client]\nflags = []\n[mods]\n"},
		{"same is untouched", three + "[java.client]\nmemory = '4096M'\nflags = [ ]\n", model.SideClient, model.JavaSettings{Memory: 4096, MinMemory: 0, Flags: []string{}}, three + "[java.client]\nmemory = '4096M'\nflags = [ ]\n"},
		{"unset differs from empty", three + "[java.client]\nmemory = \"4G\"\nflags = []\n", model.SideClient, set(4096, 0), three + "[java.client]\nmemory = \"4G\"\n"},
		{"removes the table, not the format", three + "[java.client]\nmemory = \"4G\"\nflags = [\n]\n# s\n[java.server]\nmemory = \"1G\"\n", model.SideClient, model.JavaSettings{}, three + "# s\n[java.server]\nmemory = \"1G\"\n"},
		{"removes an empty table", three + "[java.client]\n[mods]\n", model.SideClient, model.JavaSettings{}, three + "[mods]\n"},
		{"nothing to remove", header, model.SideClient, model.JavaSettings{}, header},
		{"inside [java]", three + "[java]\nclient = { memory = \"1G\" } # c\n", model.SideServer, set(2048, 0), three + "[java]\nclient = { memory = \"1G\" } # c\nserver = { memory = \"2G\" }\n"},
		{"inline table", three + "[java]\nclient = { memory = \"1G\" } # c\n", model.SideClient, set(2048, 0), three + "[java]\nclient = { memory = \"2G\" } # c\n"},
		{"dotted keys", "java.client.memory = \"1G\"\n" + three, model.SideClient, set(1024, 512), "java.client.memory = \"1G\"\njava.client.min_memory = \"512M\"\n" + three},
		{"dotted other side", "java.client.memory = \"1G\"\n" + three, model.SideServer, set(1024, 0), "java.client.memory = \"1G\"\njava.server = { memory = \"1G\" }\n" + three},
		{"windows line ends", strings.ReplaceAll(header, "\n", "\r\n"), model.SideClient, set(1024, 512), strings.ReplaceAll(three+"\n[java.client]\nmemory = \"1G\"\nmin_memory = \"512M\"\n", "\n", "\r\n")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := SetJava([]byte(tt.in), tt.side, tt.s)
			if err != nil || string(out) != tt.want {
				t.Fatalf("%v\ngot:\n%s\nwant:\n%s", err, out, tt.want)
			}
			m, err := Parse(out)
			if err != nil || !m.Java.Get(tt.side).Equal(tt.s) {
				t.Fatalf("%+v %v", m, err)
			}
		})
	}
}

func TestSetJavaErrors(t *testing.T) {
	three := strings.Replace(header, "format = 1", "format = 3", 1)
	some := model.JavaSettings{Memory: 2048, MinMemory: 0, Flags: nil}
	for name, tt := range map[string]struct {
		in   string
		s    model.JavaSettings
		code model.Code
		hint string
	}{
		"broken file":               {"{", some, model.CodeManifestInvalid, "Fix"},
		"bad settings":              {header, model.JavaSettings{Memory: 0, MinMemory: 0, Flags: []string{"-cp"}}, model.CodeUsage, "launcher"},
		"comment inside the list":   {three + "[java.client]\nflags = [\n\"-XX:+A\", # why\n]\n", model.JavaSettings{Memory: 0, MinMemory: 0, Flags: []string{"-XX:+B"}}, model.CodeManifestInvalid, `java.client = { flags = ["-XX:+B"] }`},
		"other side inline at root": {"java = { server = {} }\n" + three, some, model.CodeManifestInvalid, `java.client = { memory = "2G" }`},
		"remove from an inline one": {"java = { client = { memory = \"1G\" } }\n" + three, model.JavaSettings{}, model.CodeManifestInvalid, "Remove java.client"},
	} {
		out, err := SetJava([]byte(tt.in), model.SideClient, tt.s)
		var e *model.Error
		if !errors.As(err, &e) || e.Code != tt.code || !strings.Contains(e.Hint, tt.hint) {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}

func TestJavaErrorsAreLocated(t *testing.T) {
	three := strings.Replace(header, "format = 1", "format = 3", 1)
	for body, want := range map[string][2]string{
		"[java.client]\nmemory = \"1G\"\nmin_memory = \"2G\"\n": {"line 10: java.client.min_memory: min_memory 2G is more", "raise memory"},
		"[java.server]\nflags = [\"-XX:Flags=1\"]\n":            {"line 9: java.server.flags", "launcher"},
		"[java.server]\nflags = [\"-XX:MaxRAM=1g\"]\n":          {"line 9: java.server.flags", "Use memory"},
		"[java.server]\nmemory = \"1025G\"\n":                   {"line 9: java.server.memory", "10G"},
	} {
		_, err := Parse([]byte(three + body))
		var e *model.Error
		if !errors.As(err, &e) || e.Code != model.CodeManifestInvalid || !strings.Contains(e.Message, want[0]) || !strings.Contains(e.Hint, want[1]) {
			t.Errorf("%q: %v", body, err)
		}
	}
	_, err := Parse([]byte(header + "[java.client]\n"))
	if err == nil || !strings.Contains(err.Error(), "needs format = 3") {
		t.Errorf("format 1: %v", err)
	}
}

func TestJavaSurvives(t *testing.T) {
	src := strings.Replace(header, "format = 1", "format = 3", 1) + "[java.client]\nflags = []\n[java.server]\nmemory = \"8G\"\n[mods]\n"
	m, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []int{0, FormatJava} {
		m.Format = format
		out, err := Render(m)
		if err != nil || !strings.Contains(string(out), "format = 3\n") {
			t.Fatalf("%v\n%s", err, out)
		}
		again, err := Parse(out)
		if err != nil || !again.Java.Client.Equal(m.Java.Client) || !again.Java.Server.Equal(m.Java.Server) {
			t.Fatalf("%+v %v", again, err)
		}
	}
	if out, err := SetEntry([]byte(src), model.TypeMod, "x", Entry{}); err != nil || string(out) != src+"x = {}\n" {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := SetVersions([]byte(src), "1.21.4", "21.4.9"); err != nil || !strings.Contains(string(out), "flags = []") {
		t.Fatalf("%v\n%s", err, out)
	}
}
