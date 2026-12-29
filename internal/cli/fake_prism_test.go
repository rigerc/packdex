package cli_test

import (
	"fmt"
	"os"
	"strings"
)

// runFakePrism is a launcher program that records its arguments and whether
// packdex credentials reached it. FAKEPRISM_FAIL makes it exit with an error.
func runFakePrism() {
	logPath := os.Getenv("PACKDEX_TEST_LAUNCHER_LOG")
	if logPath == "" {
		os.Exit(99)
	}
	line := strings.Join(os.Args[1:], "|")
	if secret := os.Getenv("CURSEFORGE_API_KEY"); secret != "" {
		line += " SECRET=" + secret
	}
	if err := os.WriteFile(logPath, []byte(line+"\n"), 0o600); err != nil { // #nosec G703 -- a test helper process
		os.Exit(98)
	}
	fmt.Println("fake launcher out")
	_, _ = fmt.Fprintln(os.Stderr, "fake launcher err")
	if os.Getenv("FAKEPRISM_FAIL") != "" {
		os.Exit(1)
	}
}
