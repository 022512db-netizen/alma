package sysinfo

import (
	"encoding/binary"

	"golang.org/x/sys/unix"
)

// totalMem is os.totalmem(): hw.memsize.
func totalMem() uint64 {
	n, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return 0
	}
	return n
}

// freeMem is os.freemem() as libuv reads it on macOS: the free pages
// (host_statistics free_count, the same count vm.page_free_count gives).
func freeMem() uint64 {
	n, err := unix.SysctlUint32("vm.page_free_count")
	if err != nil {
		return 0
	}
	return uint64(n) * uint64(unix.Getpagesize())
}

// load1 is os.loadavg()[0]: vm.loadavg is struct loadavg { fixpt_t
// ldavg[3]; long fscale; }.
func load1() float64 {
	b, err := unix.SysctlRaw("vm.loadavg")
	if err != nil || len(b) < 16 {
		return 0
	}
	scale := binary.LittleEndian.Uint64(b[len(b)-8:])
	if scale == 0 {
		return 0
	}
	return float64(binary.LittleEndian.Uint32(b[0:4])) / float64(scale)
}
