//go:build !windows && !linux && !darwin

package terminal

// procName gives no name where the system's process table is not read.
func procName(int) string { return "" }
