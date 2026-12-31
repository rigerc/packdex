package installer

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"testing"
	"time"
)

// helperEnv makes the re-executed test binary act as Java running an installer,
// so that the fake works without shell scripts. Its value says what it does.
const helperEnv = "PACKDEX_TEST_HELPER"

func TestMain(m *testing.M) {
	if mode := os.Getenv(helperEnv); mode != "" {
		os.Exit(fakeInstaller(mode, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeInstaller(mode string, args []string) int {
	if slices.Contains(args, "sleep") {
		time.Sleep(time.Minute)
		return 0
	}
	switch mode {
	case "ok":
		cwd, err := os.Getwd()
		if err != nil {
			return 70
		}
		fmt.Printf("args %q\nin %s\nsecret=%q\n", args, cwd, os.Getenv("PACKDEX_PARENT_ONLY"))
	case "fail":
		for i := range 40 {
			fmt.Println("line " + strconv.Itoa(i))
		}
		fmt.Println("\x1b[31mbroken\x1b[0m\x07")
		return 1
	case "silent":
		return 1
	case "child":
		child := exec.Command(os.Args[0], "sleep") //nolint:gosec // the test binary
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			return 70
		}
		fmt.Println("started")
		time.Sleep(time.Minute)
	}
	return 0
}
