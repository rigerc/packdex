//go:build !windows

package install

import (
	"errors"
	"syscall"
)

func isSharingViolation(error) bool { return false }

func isCrossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }
