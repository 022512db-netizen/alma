package herdr

import (
	"errors"
	"regexp"
	"strconv"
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

var slVDMonitorRE = regexp.MustCompile(`"(?:LegacyManufacturerID|DisplayVendorID)"\s*=\s*(\d+)`)

// SlVDMonitorVendors is the vendors of the monitors in `ioreg -l` output
// (the same numbers as CoreGraphics' vendor number): on Apple silicon each
// connected monitor's DisplayAttributes carry ProductAttributes'
// LegacyManufacturerID, on an Intel Mac its display service carries
// DisplayVendorID. A virtual display (another app's) has neither.
func SlVDMonitorVendors(ioreg []byte) map[uint32]bool {
	vs := map[uint32]bool{}
	for _, m := range slVDMonitorRE.FindAllSubmatch(ioreg, -1) {
		if v, err := strconv.ParseUint(string(m[1]), 10, 32); err == nil {
			vs[uint32(v)] = true
		}
	}
	return vs
}
