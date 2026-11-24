package server

import (
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// darwinMajor is os.release()'s major number (0 when unknown).
func darwinMajor() int {
	rel, err := unix.Sysctl("kern.osrelease")
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.SplitN(rel, ".", 2)[0])
	if err != nil {
		return 0
	}
	return n
}
