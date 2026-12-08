//go:build !darwin

package app

func qhPressedKey() uint16 { return 0 }

func qhHeld(uint16) bool { return false }
