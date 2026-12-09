package herdr

import (
	"errors"
	"time"
)

// The display at the phone's shape (remote desktop, "Fit to phone
// screen"): its size, worked out the same everywhere so tests run on any
// OS. The display itself is macOS only (sl_vdisplay_darwin.go).

// SlVirtualDisplayInfo is where the display is on the Mac's desktop.
type SlVirtualDisplayInfo struct {
	ID     uint32  `json:"displayId"`
	X      float64 `json:"x"` // points
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Scale  float64 `json:"scale"`
}

// slVDMaxPixels is the most pixels either edge may have (macOS keeps a
// virtual display's mode at or under its descriptor's maxPixels; 4096 is
// what every Apple-silicon Mac drives).
const slVDMaxPixels = 4096

// The display's short edge, in points. Twice the phone's points reads
// like a small laptop on the phone (a 390-point-wide iPhone shows 780 Mac
// points, text at about half its size), and most Mac windows' minimum
// widths fit; the cap keeps a tablet's display from turning into a wall.
const (
	slVDShortMin = 720
	slVDShortMax = 1200
)

// SlVDSize is the display, in points (drawn at 2×), for a phone showing
// the picture in phoneW×phoneH points: the phone's own shape, so the
// picture fills it with no black bars. Both edges are even, and neither
// is over slVDMaxPixels/2.
func SlVDSize(phoneW, phoneH float64) (int, int) {
	if phoneW <= 0 || phoneH <= 0 {
		return 0, 0
	}
	short, long := phoneW, phoneH
	if short > long {
		short, long = long, short
	}
	ratio := long / short
	s := min(max(short*2, slVDShortMin), slVDShortMax)
	l := s * ratio
	if limit := float64(slVDMaxPixels / 2); l > limit {
		s, l = limit/ratio, limit
	}
	even := func(v float64) int { return max(2, int(v+0.5)&^1) }
	if phoneW <= phoneH {
		return even(s), even(l)
	}
	return even(l), even(s)
}

// slVDFitFactors match the mobile "Display Size" choices (Larger Text 1.0,
// Default 1.3, More Space 1.6). Pre-registering the same-aspect sibling modes
// lets SlVDHelperMain switch between them in place (~150ms) without tearing
// down and respawning the virtual display.
var slVDFitFactors = [...]float64{1.0, 1.3, 1.6}

// SlVDModes lists the 2× point modes to register for a display initially asked
// at w×h points: (w, h) comes first so macOS locks the display's aspect ratio
// to it, followed by distinct same-aspect sibling modes for the other display
// size factors.
func SlVDModes(w, h int) [][2]int {
	if w <= 0 || h <= 0 {
		return nil
	}
	out := [][2]int{{w, h}}
	seen := map[[2]int]bool{{w, h}: true}
	add := func(pw, ph float64) {
		cw, ch := SlVDSize(pw, ph)
		if cw == 0 || !SlVDSameShape(cw, ch, float64(w), float64(h)) {
			return
		}
		k := [2]int{cw, ch}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	bw, bh := float64(w)/2, float64(h)/2
	for _, from := range slVDFitFactors {
		for _, to := range slVDFitFactors {
			if from == to {
				continue
			}
			scale := to / from
			add(bw*scale, bh*scale)
		}
	}
	return out
}

// SlVDMatchMode picks the registered mode closest to wantW×wantH: an exact
// match first, otherwise the nearest mode within ±4 points on each axis (to
// absorb rounding across ScreenFitSize factors on the same aspect ratio).
func SlVDMatchMode(modes [][2]int, wantW, wantH int) (int, int, bool) {
	bestDist := 9
	var bw, bh int
	for _, m := range modes {
		if m[0] == wantW && m[1] == wantH {
			return m[0], m[1], true
		}
		dw := m[0] - wantW
		if dw < 0 {
			dw = -dw
		}
		dh := m[1] - wantH
		if dh < 0 {
			dh = -dh
		}
		if dw <= 4 && dh <= 4 && dw+dh < bestDist {
			bestDist = dw + dh
			bw, bh = m[0], m[1]
		}
	}
	if bestDist <= 8 {
		return bw, bh, true
	}
	return 0, 0, false
}

// SlVDSameShape says whether a w×h display already shows a phone of
// phoneW×phoneH points without bars worth remaking it for (under 2%).
func SlVDSameShape(w, h int, phoneW, phoneH float64) bool {
	if w <= 0 || h <= 0 || phoneW <= 0 || phoneH <= 0 {
		return false
	}
	a, b := float64(w)/float64(h), phoneW/phoneH
	d := a/b - 1
	return d < 0.02 && d > -0.02
}

// SlVDBeside is where the display goes beside the Mac's main one (at
// mainX, mainY): to its left, never its right. macOS 26.2 makes a display
// that comes on the right or off a right-hand corner the main one and
// keeps making it so (HQ, 2026-11-28: right 0 runs of 6 held, top-right
// corner 0 of 6, left 3 of 6); on the left it mostly stays a second
// display. Slot 0 sits against the left edge, tops aligned; slot 1, the
// display that takes over from slot 0's at a new shape (slVDMgr in
// app/sl_vdisplay.go), above it, off the top-left corner: for a moment
// both are there, and two displays that overlap macOS settles by moving
// one somewhere of its choosing. The pointer can cross onto it at the
// left edge: macOS has no way to keep it out of a display.
func SlVDBeside(mainX, mainY float64, w, h, slot int) (int, int) {
	if slot == 1 {
		return int(mainX) - w, int(mainY) - h
	}
	return int(mainX) - w, int(mainY)
}

// SlVDSlots is how many displays at the phone's shape there can be at
// once: the one showing and, for a moment, the one it took over from.
const SlVDSlots = 2

// ErrSlVDShape: the display has no mode of the shape asked; it takes a
// new display (macOS fixes a display's modes when it comes).
var ErrSlVDShape = errors.New("CGVirtualDisplay: no mode of that shape; it needs a new display")

// SlVDOnMain runs f on the app's main thread, without waiting for it (the
// app sets it: mygo's main loop). Accessibility on this process's own
// windows is no IPC: AppKit answers it on the calling thread, and moving
// an NSWindow off the main thread is fatal ("Must only be used from the
// main thread"). Alma 0.4.1325 died that way at 17:08:24 on 2026-11-30:
// a fold's new shape handed the old phone display's windows over 1.5 s
// later from a timer goroutine, its own window among them; the phone's
// display went with the app, and the phone went on showing (and aiming
// at) a display that was gone.
var SlVDOnMain func(f func())

// slVDReask is how long the helper gives macOS to show the 2× mode it set
// before it sets it again. Each set is a whole display reconfiguration in
// WindowServer (every display's mode set again, its cached arrangement
// rebuilt). Set every 25 ms while macOS 14 still had the new display at
// 1×1, it kept WindowServer reconfiguring for seconds (hundreds of "has
// 1x1 bounds" a minute), ScreenCaptureKit timed out on the same displays,
// and the phone's picture stayed black 15–30 s on its first connection
// (Discord: fengweilin, an RX 560 Mac on macOS 14).
const slVDReask = time.Second

// slVDAskMode says whether the helper sets the 2× mode (again) now: never
// while the display's mode is the 2× one already (its bounds just haven't
// caught up), else the first time and then once per slVDReask.
func slVDAskMode(asked bool, since time.Duration, modeAt2x bool) bool {
	if modeAt2x {
		return false
	}
	return !asked || since >= slVDReask
}
