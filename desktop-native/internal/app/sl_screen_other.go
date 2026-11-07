//go:build !darwin

package app

// slScreenAccess: no Screen Recording permission off macOS (the shim keeps
// its own answer).
func slScreenAccess() (granted, known bool) { return false, false }
