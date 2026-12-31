// Package sysmem tells how much memory this computer has.
package sysmem

// Total returns the memory in MiB that programs here can use, or 0 when the
// system does not say. In a container it is the container's limit.
func Total() int { return toMiB(total()) }

// toMiB rounds down and takes what cannot be real as unknown.
func toMiB(bytes uint64) int {
	const mib, most = 1 << 20, 1 << 30
	if n := bytes / mib; n < most {
		return int(n)
	}
	return 0
}
