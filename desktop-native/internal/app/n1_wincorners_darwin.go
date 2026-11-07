package app

import (
	"strconv"
	"strings"
	"syscall"
)

func n1MacMajorVersion() int {
	v, err := syscall.Sysctl("kern.osproductversion")
	if err != nil {
		return 0
	}
	major, _ := strconv.Atoi(strings.SplitN(v, ".", 2)[0])
	return major
}
