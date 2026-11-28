package app

import (
	"encoding/json"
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

// n1LargeRadius is the radius Alma rounded its windows to before they
// followed the system's (796a87534): macOS 26's toolbar window radius.
const n1LargeRadius = 26

// n1LargeCorners is ui.largeWindowCorners (Settings > User Interface >
// Advanced, macOS 26 and later): the windows keep n1LargeRadius where
// the system rounds them less (16 on macOS 27), and the cards and the
// composer inside stay concentric with it. Main thread.
var n1LargeCorners bool

// n1LargeCornersOffered tells whether the setting applies: on macOS 26
// and later, where Alma rounds its windows itself.
func n1LargeCornersOffered() bool { return n1MacMajor() >= 26 }

// N1LaunchCorners reads ui.largeWindowCorners from the settings read at
// launch, so that the first window opens with its corners. Call it
// before the first window.
func N1LaunchCorners(settingsJSON string) {
	var s struct {
		UI struct {
			LargeWindowCorners bool `json:"largeWindowCorners"`
		} `json:"ui"`
	}
	if settingsJSON != "" && json.Unmarshal([]byte(settingsJSON), &s) == nil {
		n1LargeCorners = s.UI.LargeWindowCorners
	}
}

// n1SyncCorners follows ui.largeWindowCorners once the settings are in:
// a change rounds the open windows anew and redraws them, their cards'
// radii following n1MacWindowRadius. Windows opened later read it when
// they are made. Called each frame from the main and Settings windows.
func (a *App) n1SyncCorners() {
	if a.settingsTree == nil {
		return
	}
	on := truthy(a.settingAt("ui.largeWindowCorners"))
	if on == n1LargeCorners {
		return
	}
	n1LargeCorners = on
	if !n1LargeCornersOffered() {
		return
	}
	r := n1MacWindowRadius()
	wins := []*mygo.Window{a.win, a.sw.win}
	if a.qw.qc != nil {
		wins = append(wins, a.qw.qc.win)
	}
	for _, w := range wins {
		if w != nil {
			w.SetCornerRadius(r)
			w.Invalidate()
		}
	}
}

// n1MacWindowRadius is --window-radius: 10 before macOS 26, the system's
// own after it (N1ProbeWindowRadius), 26 when that is unknown or the
// user keeps the large corners (n1LargeCorners).
func n1MacWindowRadius() int {
	if m := n1MacMajor(); m > 0 && m < 26 {
		return 10
	}
	if n1LargeCorners {
		return n1LargeRadius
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
