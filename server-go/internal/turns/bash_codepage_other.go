//go:build !windows

package turns

// Elsewhere a program's output is UTF-8 (or read as it, as Node does).
func bashCodepageCut([]byte) (int, bool)       { return 0, false }
func bashDecodeCodepage([]byte) (string, bool) { return "", false }
