//go:build linux

package game

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func supported() error { return nil }

// processIdentity tells the process with this ID from any other that had or will
// have it: the boot, and when it started in it. ok is false when there is no such
// process, or it has ended and only waits to be collected.
func processIdentity(pid int) (identity string, ok bool, err error) {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	// The name of the program is in parentheses and can have spaces and more
	// parentheses; the state is the first field after it, the start the 20th.
	const state, start = 0, 19
	fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	if len(fields) <= start {
		return "", false, fmt.Errorf("/proc/%d/stat has too few fields", pid)
	}
	if fields[state] == "Z" || fields[state] == "X" {
		return "", false, nil
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(string(boot)) + ":" + fields[start], true, nil
}

// detach gives the game a session of its own, so that closing the terminal or
// packdex does not end it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func terminateGroup(group int) error { return signalGroup(group, syscall.SIGTERM) }

func killGroup(group int) error { return signalGroup(group, syscall.SIGKILL) }

// signalGroup signals a process group. An empty one is not an error.
func signalGroup(group int, signal syscall.Signal) error {
	if err := syscall.Kill(-group, signal); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

func exitCode(state *os.ProcessState) int {
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return state.ExitCode()
}
