package server

import (
	"fmt"
	"os"
	"testing"

	"github.com/rigerc/packdex/internal/testenv"
)

// helperEnv makes the re-executed test binary act as the program it names instead
// of running tests, so that fakes work without shell scripts.
const helperEnv = "PACKDEX_TEST_HELPER"

// helpers are those programs; each test file adds its own in init.
var helpers = map[string]func(){}

func TestMain(m *testing.M) {
	testenv.FastChildren()
	if name := os.Getenv(helperEnv); name != "" {
		helper, ok := helpers[name]
		if !ok {
			fmt.Fprintln(os.Stderr, "unknown test helper", name)
			os.Exit(2)
		}
		helper()
		os.Exit(0)
	}
	os.Exit(m.Run())
}
