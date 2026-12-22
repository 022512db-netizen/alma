//go:build !windows

package nupdate

// hideDir: a leading dot already hides the folder.
func hideDir(string) {}
