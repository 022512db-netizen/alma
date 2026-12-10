//go:build !unix

package linuxscreen

// fileOwner: files have no owner uid here.
func fileOwner(string) (int, bool) { return 0, false }
