package installer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// killWhole makes cancelling cmd end everything it started.
func killWhole(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		taskkill := filepath.Join(os.Getenv("SystemRoot"), "System32", "taskkill.exe")
		err := exec.Command(taskkill, "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run() //nolint:gosec // fixed program
		if err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}
