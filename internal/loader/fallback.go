package loader

import "github.com/rigerc/packdex/internal/model"

// fallback is the newest release per NeoForge line known at build time, from
// the live maven of 2026-12-30. Init uses it when the maven cannot be
// reached; it is allowed to be out of date. Only lines that had a release
// are in it: a beta-only line falls through.
var fallback = map[string]string{
	"47.1":   "47.1.106",
	"20.2":   "20.2.93",
	"20.4":   "20.4.253",
	"20.6":   "20.6.144",
	"21.0":   "21.0.167",
	"21.1":   "21.1.269",
	"21.3":   "21.3.100",
	"21.4":   "21.4.161",
	"21.5":   "21.5.101",
	"21.8":   "21.8.57",
	"21.10":  "21.10.64",
	"21.11":  "21.11.48",
	"26.1.2": "26.1.2.130",
	"26.2.0": "26.2.0.95",
	"26.3.0": "26.3.0.119",
}

// Fallback returns the newest NeoForge release of the Minecraft version's
// line known at build time, and whether the line has one.
func Fallback(minecraft string) (string, bool) {
	line, err := model.LoaderLine(minecraft)
	if err != nil {
		return "", false
	}
	version, ok := fallback[line]
	return version, ok
}
