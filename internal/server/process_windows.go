package server

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// isolate puts the server in its own process group, which Ctrl+C in the console
// does not reach, so that packdex can stop the server properly.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

// processTree is a job object holding the server and all it starts. Windows ends
// them when the last handle closes, so also when packdex itself dies.
type processTree struct{ job windows.Handle }

func adopt(p *os.Process) (processTree, error) {
	none := processTree{job: 0}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return none, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))) // #nosec G103 -- the call's own contract
	if err != nil {
		return none, errors.Join(err, windows.CloseHandle(job))
	}
	// The process is not reaped yet, so its ID cannot name another one.
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false,
		uint32(p.Pid)) // #nosec G115 -- a process ID
	if err != nil {
		return none, errors.Join(err, windows.CloseHandle(job))
	}
	err = windows.AssignProcessToJobObject(job, handle)
	if err = errors.Join(err, windows.CloseHandle(handle)); err != nil {
		return none, errors.Join(err, windows.CloseHandle(job))
	}
	return processTree{job: job}, nil
}

func (t processTree) kill() { _ = windows.TerminateJobObject(t.job, 1) }

func (t processTree) release() { _ = windows.CloseHandle(t.job) }

func withHangup(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}

// interruptible cannot interrupt a console read on Windows.
func interruptible(source io.Reader) (reader io.Reader, cancel func() bool, release func()) {
	return source, func() bool { return false }, func() {}
}
