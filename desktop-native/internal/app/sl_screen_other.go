//go:build !darwin

package app

// slScreenAccess: no Screen Recording permission off macOS (the shim keeps
// its own answer).
func slScreenAccess() (granted, known bool) { return false, false }

// slAXAccess: no Accessibility permission off macOS.
func slAXAccess() (granted, known bool) { return false, false }
