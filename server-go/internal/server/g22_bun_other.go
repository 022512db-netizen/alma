//go:build !darwin

package server

// darwinMajor: not macOS.
func darwinMajor() int { return 0 }
