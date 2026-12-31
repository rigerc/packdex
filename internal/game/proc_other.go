//go:build !linux

package game

import (
	"errors"
	"os"
	"os/exec"

	"github.com/rigerc/packdex/internal/model"
)

// Only Linux can start the game so far, so no other system has one running.

func supported() error {
	return &model.Error{
		Code: model.CodeUsage, Message: "packdex cannot start the game on this system yet",
		Hint: "Link a launcher with packdex launcher link", Entries: nil, Err: nil,
	}
}

func processIdentity(int) (identity string, ok bool, err error) { return "", false, nil }

func detach(*exec.Cmd) {}

func terminateGroup(int) error { return errors.ErrUnsupported }

func killGroup(int) error { return errors.ErrUnsupported }

func exitCode(state *os.ProcessState) int { return state.ExitCode() }
