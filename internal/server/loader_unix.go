//go:build !windows

package server

import (
	"os/exec"
	"syscall"
)

// loaderKillWhole makes cancelling cmd end everything it started.
func loaderKillWhole(cmd *exec.Cmd) {
	attr := new(syscall.SysProcAttr)
	attr.Setpgid = true
	cmd.SysProcAttr = attr
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
