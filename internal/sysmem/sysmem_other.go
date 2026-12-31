//go:build !linux && !darwin && !windows

package sysmem

func total() uint64 { return 0 }
