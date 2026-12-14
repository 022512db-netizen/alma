//go:build !windows

package fswatch

func isPlatformUnsupportedWatchErr(error) bool { return false }
