//go:build !windows && !linux && !darwin

package terminal

// setTermios keeps the system's default termios where node-pty's is not
// spelled out here.
func setTermios(int) {}
