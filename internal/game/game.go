// Package game is packdex's own launcher for the Minecraft client (SPEC section
// 4.4): it gets the game, the loader and their files into a folder that all packs
// share, and starts the game for a player without an account. It never signs in,
// and it never prints; progress and output go to what it is given.
package game

import (
	"fmt"
	"regexp"

	"github.com/rigerc/packdex/internal/model"
)

// Version is one version of the game with its loader, ready to start: Mojang's
// data and the loader's profile, merged. Its files exist.
type Version struct {
	// ID is the name of the profile, such as "neoforge-21.1.219". It is what
	// ${version_name} stands for, and NeoForge needs the client jar to be named
	// after it.
	ID        string
	Minecraft string
	// Type is Mojang's release type, such as "release".
	Type      string
	MainClass string
	// JavaMajor is the Java that Mojang names for this version.
	JavaMajor int
	// AssetIndex is the name of the index in Assets.
	AssetIndex string
	// JVM and Game are the arguments before and after the main class, those of
	// Mojang first. They still have rules and ${placeholders}.
	JVM, Game []Argument
	// Classpath has absolute paths in order; the client jar is the last.
	Classpath []string
	// Libraries and Assets are the absolute folders with these files.
	Libraries, Assets string
}

// Argument is one or more arguments that are used when Rules allow it.
type Argument struct {
	Values []string
	Rules  []Rule
}

// Rule allows or forbids something on some systems. In Mojang's data the last
// rule that matches decides, and nothing is allowed when there are rules but none
// matches.
type Rule struct {
	Allow bool
	// OS is Mojang's name of a system, "" for any: linux, osx or windows.
	OS string
	// Arch is Mojang's name of a processor, "" for any: x86, x86_64 or arm64.
	Arch string
	// Versioned is set when the rule also asks for a version of the system,
	// which packdex does not know.
	Versioned bool
	// Features must all have the given value.
	Features map[string]bool
}

// System is where the game will run, in Mojang's names.
type System struct{ OS, Arch string }

// SystemOf translates the names of Go. ok is false for a system that packdex
// cannot start the game on: so far everything but Linux on x86-64.
func SystemOf(goos, goarch string) (s System, ok bool) {
	if goos == "linux" && goarch == "amd64" {
		return System{OS: "linux", Arch: "x86_64"}, true
	}
	return System{OS: "", Arch: ""}, false
}

// Allowed applies rules. A feature that is not in features is off. It is an error
// when the answer depends on something packdex does not know.
func Allowed(rules []Rule, on System, features map[string]bool) (bool, error) {
	if len(rules) == 0 {
		return true, nil
	}
	allowed := false
	for _, r := range rules {
		if r.OS != "" && r.OS != on.OS || r.Arch != "" && r.Arch != on.Arch || !hasFeatures(r.Features, features) {
			continue
		}
		if r.Versioned {
			return false, &model.Error{
				Code: model.CodePlatform, Message: "Minecraft's data has a rule about the version of " + on.OS + ", which packdex does not know",
				Hint: "Update packdex", Entries: nil, Err: nil,
			}
		}
		allowed = r.Allow
	}
	return allowed, nil
}

func hasFeatures(want, have map[string]bool) bool {
	for name, value := range want {
		if have[name] != value {
			return false
		}
	}
	return true
}

var placeholder = regexp.MustCompile(`\$\{([^}]*)\}`)

// Select returns the arguments that apply, with the placeholders filled in. A
// placeholder without a value is an error that names it: a guess could start the
// game in the wrong way.
func Select(args []Argument, on System, features map[string]bool, values map[string]string) ([]string, error) {
	var out []string
	for _, a := range args {
		ok, err := Allowed(a.Rules, on, features)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		for _, value := range a.Values {
			unknown := ""
			filled := placeholder.ReplaceAllStringFunc(value, func(found string) string {
				name := found[2 : len(found)-1]
				text, ok := values[name]
				if !ok && unknown == "" {
					unknown = name
				}
				return text
			})
			if unknown != "" {
				return nil, &model.Error{
					Code: model.CodePlatform, Message: fmt.Sprintf("Minecraft's data asks for %q, which packdex does not know", unknown),
					Hint: "Update packdex", Entries: nil, Err: nil,
				}
			}
			out = append(out, filled)
		}
	}
	return out, nil
}
