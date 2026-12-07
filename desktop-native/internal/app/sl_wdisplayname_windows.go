//go:build windows

package app

// Windows names its monitors \\.\DISPLAY1, \\.\DISPLAY2…, which says
// nothing about which is which. A computer with no monitor attached and
// several remote-desktop tools installed has a virtual display from each
// (向日葵's OrayIddDriver, ToDesk, GameViewer, MuMu), and the phone's
// display list then read "Display 1…4" with no way to tell the one that
// shows the desktop from one nobody draws on (Discord: SongRenShuo). The
// adapter behind each one names it.

import (
	"strings"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
)

var slwEnumDisplayDevicesW = slwUser32.NewProc("EnumDisplayDevicesW")

type slwDisplayDevice struct {
	Size         uint32
	DeviceName   [32]uint16
	DeviceString [128]uint16
	StateFlags   uint32
	DeviceID     [128]uint16
	DeviceKey    [128]uint16
}

type slwMonitorInfoEx struct {
	slwMonitorInfo
	Device [32]uint16
}

func init() {
	slDisplayLabel = func(d mygo.Display) string {
		if n := slwAdapterName(d.Label); n != "" {
			return n
		}
		return d.Label
	}
}

// slwAdapterName is the adapter driving a monitor's device (\\.\DISPLAY2 →
// "ToDesk Virtual Display"), "" when there is none to name.
func slwAdapterName(device string) string {
	if device == "" {
		return ""
	}
	for i := uintptr(0); i < 64; i++ {
		d := slwDisplayDevice{Size: uint32(unsafe.Sizeof(slwDisplayDevice{}))}
		if r, _, _ := slwEnumDisplayDevicesW.Call(0, i, uintptr(unsafe.Pointer(&d)), 0); r == 0 {
			break
		}
		if strings.EqualFold(syscall.UTF16ToString(d.DeviceName[:]), device) {
			return strings.TrimSpace(syscall.UTF16ToString(d.DeviceString[:]))
		}
	}
	return ""
}

// slwMonitorName is an HMONITOR's adapter name and its size in pixels.
func slwMonitorName(m uintptr) (string, int, int) {
	info := slwMonitorInfoEx{}
	info.Size = uint32(unsafe.Sizeof(info))
	if r, _, _ := slwGetMonitorInfoW.Call(m, uintptr(unsafe.Pointer(&info))); r == 0 {
		return "", 0, 0
	}
	r := info.Monitor
	return slwAdapterName(syscall.UTF16ToString(info.Device[:])), int(r.Right - r.Left), int(r.Bottom - r.Top)
}
