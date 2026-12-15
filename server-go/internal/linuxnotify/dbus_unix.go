//go:build unix

package linuxnotify

import (
	"errors"
	"syscall"
)

func isBusUnavailableOS(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)
}
