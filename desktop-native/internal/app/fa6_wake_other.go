//go:build !darwin

package app

// fa6WakeDisplayNow: the display-sleep hold is enough off macOS.
func fa6WakeDisplayNow() {}
