//go:build !linux

package secrets

// available is true where the keyring is part of the system.
func available() bool { return true }
