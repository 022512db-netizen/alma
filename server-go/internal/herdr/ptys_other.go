//go:build !darwin && !linux

package herdr

// PtyUsage is unknown here: Windows' ConPTY has no computer-wide limit.
func PtyUsage() (used, max int, ok bool) { return 0, 0, false }
