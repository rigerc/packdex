//go:build unix

package server

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"
)

// isolate puts the server in its own process group, so that the terminal's
// Ctrl+C reaches only packdex, which then stops the server properly.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// processTree is the server's process group.
type processTree struct{ group int }

func adopt(p *os.Process) (processTree, error) { return processTree{group: p.Pid}, nil }

// kill ends the group. Nothing left in it is not an error.
func (t processTree) kill() { _ = syscall.Kill(-t.group, syscall.SIGKILL) }

func (processTree) release() {}

// withHangup also ends ctx when the terminal closes: the server is in another
// process group, so it would not hear of it and would be left running.
func withHangup(ctx context.Context) (context.Context, context.CancelFunc) {
	if signal.Ignored(syscall.SIGHUP) { // nohup: the user wants it to go on
		return context.WithCancel(ctx)
	}
	return signal.NotifyContext(ctx, syscall.SIGHUP)
}

// interruptible makes a blocked read of a file, such as the terminal, return.
// Without that the read would outlive Run and swallow the next line typed. cancel
// is false for readers where this is not possible; release frees the helpers once
// the reading has ended.
func interruptible(source io.Reader) (reader io.Reader, cancel func() bool, release func()) {
	never := func() bool { return false }
	file, ok := source.(*os.File)
	if !ok {
		return source, never, func() {}
	}
	raw, err := file.SyscallConn() // unlike Fd, leaves the file's mode alone
	if err != nil {
		return source, never, func() {}
	}
	wake, waker, err := os.Pipe()
	if err != nil {
		return source, never, func() {}
	}
	return &polled{file: file, raw: raw, wake: wake}, func() bool {
		return waker.Close() == nil
	}, func() { _ = wake.Close() }
}

// polled reads a file only when there is something to read.
type polled struct {
	file *os.File
	raw  syscall.RawConn
	wake *os.File // readable once the reading is cancelled
}

func (p *polled) Read(buf []byte) (int, error) {
	wake, err := p.wake.SyscallConn()
	if err != nil {
		return 0, err
	}
	var ready error
	var cancelled bool
	err = p.raw.Control(func(fd uintptr) {
		ready = wake.Control(func(wakeFD uintptr) {
			cancelled, ready = awaitInput(int32(fd), int32(wakeFD)) // #nosec G115 -- descriptors are small
		})
	})
	if err := errors.Join(err, ready); err != nil {
		return 0, err
	}
	if cancelled {
		return 0, io.EOF
	}
	return p.file.Read(buf)
}

// awaitInput blocks until fd can be read or wake says to give up.
func awaitInput(fd, wake int32) (cancelled bool, err error) {
	fds := []unix.PollFd{{Fd: fd, Events: unix.POLLIN, Revents: 0}, {Fd: wake, Events: unix.POLLIN, Revents: 0}}
	for {
		_, err := unix.Poll(fds, -1)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return fds[1].Revents != 0, err
	}
}
