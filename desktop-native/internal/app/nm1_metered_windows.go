//go:build windows

package app

import (
	"syscall"
	"unsafe"
)

var nm1Hint = syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetNetworkConnectivityHint")

// nm1MeteredNow is GetNetworkConnectivityHint (Windows 10 2004+): a fixed
// or variable cost, or a data limit near or over, is a metered network.
func nm1MeteredNow() bool {
	if nm1Hint.Find() != nil {
		return false
	}
	var h struct {
		Level, Cost                     int32
		Approaching, Over, Roaming, pad byte
	}
	if r, _, _ := nm1Hint.Call(uintptr(unsafe.Pointer(&h))); r != 0 {
		return false
	}
	const costFixed, costVariable = 2, 3
	return h.Cost == costFixed || h.Cost == costVariable || h.Approaching != 0 || h.Over != 0 || h.Roaming != 0
}
