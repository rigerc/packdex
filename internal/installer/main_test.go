package installer

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// helperArg marks an intentional re-execution of the test binary as a fake
// installer. It cannot be triggered by an inherited environment variable.
const helperArg = "--packdex-test-helper="

func TestMain(m *testing.M) {
	for i := 1; i < len(os.Args); i++ {
		mode, ok := strings.CutPrefix(os.Args[i], helperArg)
		if !ok {
			continue
		}
		os.Args = append(os.Args[:i], os.Args[i+1:]...)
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
		child := exec.Command(os.Args[0], helperArg+"child", "sleep") //nolint:gosec // the test binary
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			return 70
		}
		fmt.Println("started")
		time.Sleep(time.Minute)
	}
	return 0
}
