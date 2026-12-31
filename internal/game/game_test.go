package game

import (
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func on(os string) Rule {
	return Rule{Allow: true, OS: os, Arch: "", Versioned: false, Features: nil}
}

func TestAllowed(t *testing.T) {
	t.Parallel()
	linux := System{OS: "linux", Arch: "x86_64"}
	not := on("osx")
	not.Allow = false
	x86, versioned, demo := on(""), on("linux"), on("")
	x86.Arch, versioned.Versioned, demo.Features = "x86", true, map[string]bool{"is_demo_user": true}
	elsewhere := versioned
	elsewhere.OS = "windows"
	for name, c := range map[string]struct {
		rules    []Rule
		features map[string]bool
		want     bool
	}{
		"no rules":         {nil, nil, true},
		"this system":      {[]Rule{on("linux")}, nil, true},
		"another system":   {[]Rule{on("windows")}, nil, false},
		"all but another":  {[]Rule{on(""), not}, nil, true},
		"another arch":     {[]Rule{x86}, nil, false},
		"feature off":      {[]Rule{demo}, nil, false},
		"feature on":       {[]Rule{demo}, map[string]bool{"is_demo_user": true}, true},
		"version, not us":  {[]Rule{elsewhere}, nil, false},
		"the last decides": {[]Rule{on("linux"), {Allow: false, OS: "linux", Arch: "", Versioned: false, Features: nil}}, nil, false},
	} {
		if got, err := Allowed(c.rules, linux, c.features); err != nil || got != c.want {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	if _, err := Allowed([]Rule{versioned}, linux, nil); model.CodeOf(err) != model.CodePlatform {
		t.Errorf("a rule about our system's version: %v", err)
	}
}

func TestSelect(t *testing.T) {
	t.Parallel()
	args := []Argument{
		{Values: []string{"-cp", "${classpath}"}, Rules: nil},
		{Values: []string{"-Dmac=${unknown}"}, Rules: []Rule{on("osx")}},
		{Values: []string{"${a}:${b}"}, Rules: nil},
	}
	system, ok := SystemOf("linux", "amd64")
	if !ok {
		t.Fatal("linux is not supported")
	}
	got, err := Select(args, system, nil, map[string]string{"classpath": "x.jar", "a": "1", "b": "${classpath}"})
	if want := []string{"-cp", "x.jar", "1:${classpath}"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("%q, %v", got, err)
	}
	if _, err := Select(args, System{OS: "osx", Arch: "arm64"}, nil, map[string]string{"classpath": "", "a": "", "b": ""}); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Errorf("err = %v", err)
	}
	if _, err := Select([]Argument{{Values: nil, Rules: []Rule{{Allow: true, OS: "", Arch: "", Versioned: true, Features: nil}}}}, system, nil, nil); err == nil {
		t.Error("a rule that cannot be decided was accepted")
	}
	if _, ok := SystemOf("linux", "arm64"); ok {
		t.Error("Mojang has no libraries for Linux on ARM")
	}
}
