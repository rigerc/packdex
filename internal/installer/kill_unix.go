//go:build !windows

package installer

import (
	"os/exec"
	"syscall"
)

// killWhole makes cancelling cmd end everything it started.
func killWhole(cmd *exec.Cmd) {
	attr := new(syscall.SysProcAttr)
	attr.Setpgid = true
	cmd.SysProcAttr = attr
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
