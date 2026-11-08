//go:build !darwin

package asdaemon

// macOSMajor is 0 off macOS. A variable so tests can pretend.
var macOSMajor = func() int { return 0 }
