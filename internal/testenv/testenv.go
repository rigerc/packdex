// Package testenv sets up the environment of the programs that tests start. Only
// tests import it.
//
// Many tests run their own test binary as a fake program. Built with -race, it
// waits atexit_sleep_ms before it exits (1s by default), on every start. A fake
// program does nothing in the background, so it needs no such wait. The test
// binary itself has read its options already and keeps them.
package testenv

import (
	"os"
	"strings"
)

const noExitSleep = "atexit_sleep_ms=0"

// GORACE returns the GORACE entry for the environment of a fake program. It keeps
// the other options of this process; for an option named twice, the last wins.
func GORACE() string {
	return "GORACE=" + options()
}

// FastChildren sets GORACE for every program that inherits the environment of
// this process. Call it from TestMain. A test that gives a program an
// environment of its own adds GORACE() to it.
func FastChildren() {
	// Setenv fails only for a malformed name or value, and these are neither.
	_ = os.Setenv("GORACE", options())
}

func options() string {
	current := os.Getenv("GORACE")
	if strings.HasSuffix(current, noExitSleep) {
		return current
	}
	return strings.TrimSpace(current + " " + noExitSleep)
}
