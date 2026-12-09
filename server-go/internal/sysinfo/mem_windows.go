package sysinfo

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// memoryStatusEx is MEMORYSTATUSEX.
type memoryStatusEx struct {
	length               uint32
	memoryLoad           uint32
	totalPhys            uint64
	availPhys            uint64
	totalPageFile        uint64
	availPageFile        uint64
	totalVirtual         uint64
	availVirtual         uint64
	availExtendedVirtual uint64
}

var globalMemoryStatusEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

func memoryStatus() (memoryStatusEx, bool) {
	st := memoryStatusEx{length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	r, _, _ := globalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&st)))
	return st, r != 0
}

// totalMem is os.totalmem(): ullTotalPhys.
func totalMem() uint64 {
	st, _ := memoryStatus()
	return st.totalPhys
}

// freeMem is os.freemem(): ullAvailPhys.
func freeMem() uint64 {
	st, _ := memoryStatus()
	return st.availPhys
}

// load1 is os.loadavg()[0], which Windows doesn't have.
func load1() float64 { return 0 }
