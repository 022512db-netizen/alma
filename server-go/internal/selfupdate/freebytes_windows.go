//go:build windows

package selfupdate

// FreeBytes: the updater runs on Linux only; Windows can't tell.
func FreeBytes(string) (float64, bool) { return 0, false }
