package herdr

// How much of a captured picture changed since the last one, told cheaply:
// the picture's brightness on a 160×90 grid against the last picture's.
// A capture that hands only changed pictures (ScreenCaptureKit) still
// hands one for every blink of a caret, turn of a spinner and tick of a
// clock, each at the session's full frame rate, every one encoded and sent
// (and refined over): the Mac's CPU went to a picture that looked still.
// The sender takes a picture whose change is that small at a few a second
// (z4SmallChange, Z4RTCSend.FrameNative); real motion (a scroll, a video,
// a window dragged) covers far more of the grid and keeps the full rate.

const (
	slGridW, slGridH = 160, 90
	// slGridTol: a sample counts as changed past this much brightness (a
	// scaled capture of the same picture comes out the same; this only
	// keeps dithering out).
	slGridTol = 3
)

// slGrid is a capture's last grid of samples (only its sample queue
// touches it).
type slGrid struct {
	w, h int
	cur  []byte
	last []byte
	ok   bool
}

// share samples a w×h picture through at (its brightness at x, y) and
// says what share of the grid changed since the last picture: 1 for the
// first, or one of another size (a new capture size, a refresh's nudge).
func (g *slGrid) share(w, h int, at func(x, y int) byte) float64 {
	if len(g.cur) != slGridW*slGridH {
		g.cur = make([]byte, slGridW*slGridH)
		g.last = make([]byte, slGridW*slGridH)
	}
	for j := range slGridH {
		y := (2*j + 1) * h / (2 * slGridH)
		for i := range slGridW {
			g.cur[j*slGridW+i] = at((2*i+1)*w/(2*slGridW), y)
		}
	}
	same := g.ok && g.w == w && g.h == h
	g.cur, g.last = g.last, g.cur
	g.w, g.h, g.ok = w, h, true
	if !same {
		return 1
	}
	changed := 0
	for i, v := range g.last {
		d := int(v) - int(g.cur[i])
		if d > slGridTol || d < -slGridTol {
			changed++
		}
	}
	return float64(changed) / float64(len(g.last))
}

// reset forgets the last picture: the next counts as all changed.
func (g *slGrid) reset() { g.ok = false }
