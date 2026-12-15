//go:build !unix

package linuxnotify

func isBusUnavailableOS(error) bool { return false }
