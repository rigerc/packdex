//go:build !linux

package prism

import "errors"

// listProcesses is not implemented on this platform; Running answers unknown.
func listProcesses() ([]process, error) {
	return nil, errors.ErrUnsupported
}
