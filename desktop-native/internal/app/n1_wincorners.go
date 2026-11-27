package app

import (
	"math"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// c1aaeb42: macOS 26 rounds windows at 26px, macOS 15 and earlier at 10px;
// a 26px page there left a light wedge in every corner. The preload stamps
// html.mac-small-window-corners before 26 and the page reads
// --window-radius; inset cards use the concentric radius, never below 6.

// n1MacMajor is the macOS major version, 0 elsewhere (n1_wincorners_*.go).
var n1MacMajor = sync.OnceValue(n1MacMajorVersion)

// n1SystemRadius is the radius AppKit gives a window with a toolbar, as
// N1ProbeWindowRadius read it: 26 on macOS 26, 16 on macOS 27. Zero until
// read, or when AppKit didn't tell.
var n1SystemRadius int

// N1ProbeWindowRadius asks AppKit how round its windows are, so that the
// windows Alma rounds itself follow the system on macOS 26 and later
// rather than a number taken from one release. Before macOS 26 the
// radius stays 10. Call it on the main thread before the first window.
func N1ProbeWindowRadius() {
	if m := n1MacMajor(); m < 26 {
		return
	}
	if r := mygo.ToolbarWindowCornerRadius(); r >= 6 && r <= 40 {
		n1SystemRadius = int(math.Round(r))
	}
}

// n1MacWindowRadius is --window-radius: 10 before macOS 26, the system's
// own after it (N1ProbeWindowRadius), 26 when that is unknown.
func n1MacWindowRadius() int {
	if m := n1MacMajor(); m > 0 && m < 26 {
		return 10
	}
	if n1SystemRadius > 0 {
		return n1SystemRadius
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

// n1ComposerGap is how far the chat composer sits above the window's
// bottom edge (its column's pb-3), the gap a composer takes before it has
// been laid out, or when it doesn't sit at the bottom (the home hero).
const n1ComposerGap = 9.75

// n1ConcentricRadius is the radius of a box that sits along the window's
// bottom edge — a composer — so that its corners follow the window's:
// the window's radius less the box's gap to the window, the nearer of
// the bottom edge and the side it is closer to (the herdr composer has
// its session line below it but the window's edge 8.125 to its right),
// at most the box's own design radius, at least 6. b is the box's last
// laid-out bounds; zero takes n1ComposerGap. On macOS 27 the window is
// 16 round, and a fixed 18.875 composer bulged past it.
func n1ConcentricRadius(c *ui.Context, b ui.Rect, most float32) float32 {
	gap := float32(n1ComposerGap)
	if w, h := c.Size(); b.H > 0 && h > 0 {
		gap = max(min(h-(b.Y+b.H), b.X, w-(b.X+b.W)), 0)
	}
	return min(most, max(float32(n1MacWindowRadius())-gap, 6))
}
