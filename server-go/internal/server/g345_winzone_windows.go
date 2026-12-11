package server

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// dynamicTZI is DYNAMIC_TIME_ZONE_INFORMATION.
type dynamicTZI struct {
	Bias                        int32
	StandardName                [32]uint16
	StandardDate                windows.Systemtime
	StandardBias                int32
	DaylightName                [32]uint16
	DaylightDate                windows.Systemtime
	DaylightBias                int32
	TimeZoneKeyName             [128]uint16
	DynamicDaylightTimeDisabled uint8
}

var (
	kernel32Zone   = windows.NewLazySystemDLL("kernel32.dll")
	procDynamicTZI = kernel32Zone.NewProc("GetDynamicTimeZoneInformation")
	procUserGeoID  = kernel32Zone.NewProc("GetUserGeoID")
	procGeoInfoW   = kernel32Zone.NewProc("GetGeoInfoW")
)

const (
	geoClassNation = 16
	geoISO2        = 4
	tzIDInvalid    = 0xFFFFFFFF
)

func init() {
	winZoneProbe = func() (winZoneInfo, bool) {
		if procDynamicTZI.Find() != nil || procUserGeoID.Find() != nil || procGeoInfoW.Find() != nil {
			return winZoneInfo{}, false
		}
		var tzi dynamicTZI
		if r, _, _ := procDynamicTZI.Call(uintptr(unsafe.Pointer(&tzi))); uint32(r) == tzIDInvalid {
			return winZoneInfo{}, false
		}
		z := winZoneInfo{key: windows.UTF16ToString(tzi.TimeZoneKeyName[:]), dstOff: tzi.DynamicDaylightTimeDisabled != 0}
		geo, _, _ := procUserGeoID.Call(geoClassNation)
		var buf [3]uint16
		if n, _, _ := procGeoInfoW.Call(geo, geoISO2, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0); n != 0 {
			z.region = windows.UTF16ToString(buf[:])
		}
		return z, true
	}
}
