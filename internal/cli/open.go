package cli

import (
	"os/exec"
	"runtime"
)

// OpenFile shows a file in the program that the system uses for it. It does not
// wait for that program.
func OpenFile(path string) error {
	name, args := opener(runtime.GOOS, path)
	cmd := exec.Command(name, args...) // #nosec G204 -- a fixed program with a page that packdex just wrote
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func opener(system, path string) (string, []string) {
	switch system {
	case "darwin":
		return "open", []string{path}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", path}
	default:
		return "xdg-open", []string{path}
	}
}
