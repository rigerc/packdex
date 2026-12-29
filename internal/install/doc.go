// Package install builds and updates a game folder from a pack (SPEC section
// 4): the install state, planning, a recoverable apply step, the Git source,
// target selection and capture. It never deletes a file that packdex did not
// install, and never destroys content it did not write itself.
package install
