//go:build !linux

package launcher

import "errors"

// ListProcesses is not implemented on this platform; Running answers unknown.
func ListProcesses() ([]Process, error) {
	return nil, errors.ErrUnsupported
}
