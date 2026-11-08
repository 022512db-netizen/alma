package asdaemon

import (
	"strconv"
	"strings"
	"syscall"
)

// macOSMajor is the running macOS's major version (0 when unknown). A
// variable so tests can pretend.
var macOSMajor = func() int {
	v, err := syscall.Sysctl("kern.osproductversion")
	if err != nil {
		return 0
	}
	major, _, _ := strings.Cut(v, ".")
	n, _ := strconv.Atoi(major)
	return n
}
