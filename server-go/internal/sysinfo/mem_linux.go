package sysinfo

import (
	"os"
	"strconv"
	"strings"
)

// meminfo is a /proc/meminfo field in bytes (its kB times 1024).
func meminfo(field string) (uint64, bool) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		rest, ok := strings.CutPrefix(line, field+":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			return 0, false
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		return n * 1024, err == nil
	}
	return 0, false
}

// totalMem is os.totalmem(): MemTotal, as libuv reads it.
func totalMem() uint64 {
	n, _ := meminfo("MemTotal")
	return n
}

// freeMem is os.freemem(): MemAvailable, as libuv reads it.
func freeMem() uint64 {
	n, _ := meminfo("MemAvailable")
	return n
}

// load1 is os.loadavg()[0]: /proc/loadavg's first number.
func load1() float64 {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	n, _ := strconv.ParseFloat(f[0], 64)
	return n
}
