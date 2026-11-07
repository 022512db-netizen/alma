package app

import "sync"

// c1aaeb42: macOS 26 rounds windows at 26px, macOS 15 and earlier at 10px;
// a 26px page there left a light wedge in every corner. The preload stamps
// html.mac-small-window-corners before 26 and the page reads
// --window-radius; inset cards use the concentric radius, never below 6.

// n1MacMajor is the macOS major version, 0 elsewhere (n1_wincorners_*.go).
var n1MacMajor = sync.OnceValue(n1MacMajorVersion)

// n1MacWindowRadius is --window-radius: 26, or 10 before macOS 26.
func n1MacWindowRadius() int {
	if m := n1MacMajor(); m > 0 && m < 26 {
		return 10
	}
	return 26
}

// n1WindowCardRadius is --window-card-radius: the window radius less the
// m-2.5 gutter (0.625rem), at least 6.
func n1WindowCardRadius() float32 {
	return max(float32(n1MacWindowRadius())-8.125, 6)
}

// n1WindowCardRadiusSm is --window-card-radius-sm: less m-2 (0.5rem).
func n1WindowCardRadiusSm() float32 {
	return max(float32(n1MacWindowRadius())-6.5, 6)
}
