package server

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/testenv"
)

// helperArg marks an intentional re-execution of the test binary as a fake
// server process. It cannot be triggered by an inherited environment variable.
const helperArg = "--packdex-test-helper="

// helpers are those programs; each test file adds its own in init.
var helpers = map[string]func(){}

func TestMain(m *testing.M) {
	testenv.FastChildren()
	for i := 1; i < len(os.Args); i++ {
		name, ok := strings.CutPrefix(os.Args[i], helperArg)
		if !ok {
			continue
		}
		helper, ok := helpers[name]
		if !ok {
			fmt.Fprintln(os.Stderr, "unknown test helper", name)
			os.Exit(2)
		}
		os.Args = append(os.Args[:i], os.Args[i+1:]...)
		helper()
		os.Exit(0)
	}
	os.Exit(m.Run())
}
