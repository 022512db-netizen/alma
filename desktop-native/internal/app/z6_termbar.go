package app

import (
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The terminal screen's bar where scroll bars do not overlay (Windows,
// Linux). ScreenView's box is overflow-y-auto with scrollbar-gutter:
// stable under index.css's `scrollbar-width: thin; scrollbar-color`, so
// Chromium 151 there draws its classic thin bar (measured on Windows 11
// and Ubuntu 24.04, z6-out/q1): a 10px gutter kept whether or not the
// box scrolls, the bar drawn always while it does; a 10×10 arrow button
// at each end holding a triangle 6 wide in the thumb's color (apex 2.5
// from the end on Windows, 3.5 on Linux, base at 7); a 6px pill 2px in,
// travelling 2px inside the arrows, 11px at least; the thumb color
// scrollbar-color's, a hovered or pressed thumb or live arrow #5a5a5a
// (dark #bdb9bb); an arrow scrolls 40px, the track a page (87.5% of the
// box, at least box−40), both repeating while held (250ms, then 50ms).
const (
	z6cbGutter  = 10
	z6cbArrow   = 10
	z6cbThumbW  = 6
	z6cbThumbIn = 2
	z6cbEnds    = 2
	z6cbMin     = 11
	z6cbStep    = 40
	z6cbDelay   = 250 * time.Millisecond
	z6cbRepeat  = 50 * time.Millisecond
)

// z6cb is the classic bar's press: which part is held and when it fires
// next; at is the pointer.
type z6cb struct {
	press int // -1/1 the up/down arrow, -2/2 the track above/below the thumb
	next  time.Time
	y     float32
	at    ui.Point
}

func z6Classic() bool { return !ui.ScrollbarsOnScroll }

// z6cbGutterW is the width the bar's gutter takes from the screen.
func z6cbGutterW() float32 {
	if z6Classic() {
		return z6cbGutter
	}
	return 0
}

// z6PageStep is Chromium's page for a box h tall: 87.5% of it, keeping
// at most 40px of the last page.
func z6PageStep(h float32) float32 { return max(h*0.875, h-40, 1) }

// z6cbThumb is the classic thumb's start and length in a box h tall.
func (st *hdtScreenState) z6cbThumb(h float32) (start, length float32) {
	lo, span := float32(z6cbArrow+z6cbEnds), h-2*(z6cbArrow+z6cbEnds)
	content := max(st.contentH, h)
	if span <= 0 {
		return lo, 0
	}
	length = min(max(span*h/content, z6cbMin), span)
	if st.maxY <= 0 {
		return lo, span
	}
	return lo + (span-length)*hdtClamp(st.scrollY/st.maxY, 0, 1), length
}

// z6cbOn reports whether x is on the gutter.
func (st *hdtScreenState) z6cbOn(x float32) bool {
	return x >= st.viewW-z6cbGutter && x <= st.viewW
}

// z6cbPress takes a press at x, y in the gutter: an arrow or the track
// scrolls and repeats while held, the thumb drags.
func (st *hdtScreenState) z6cbPress(x, y float32) bool {
	if !st.z6cbOn(x) {
		return false
	}
	if st.maxY <= 0 {
		return true // the gutter, empty
	}
	h := st.viewH
	s, l := st.z6cbThumb(h)
	switch {
	case y < z6cbArrow:
		st.z6cb.press = -1
	case y >= h-z6cbArrow:
		st.z6cb.press = 1
	case y < s:
		st.z6cb.press = -2
	case y > s+l:
		st.z6cb.press = 2
	default:
		st.barS.dragging, st.barS.grab = true, y-s
		return true
	}
	st.z6cb.y = y
	st.z6cbFire()
	st.z6cb.next = time.Time{} // set by the next layout, on the frames' clock
	return true
}

// z6cbFire scrolls once for the held part.
func (st *hdtScreenState) z6cbFire() {
	switch st.z6cb.press {
	case -1, 1:
		st.scrollY = hdtClamp(st.scrollY+float32(st.z6cb.press)*z6cbStep, 0, st.maxY)
	case -2, 2:
		// The track repeats until the thumb reaches the pointer.
		s, l := st.z6cbThumb(st.viewH)
		if (st.z6cb.press < 0 && st.z6cb.y >= s) || (st.z6cb.press > 0 && st.z6cb.y <= s+l) {
			return
		}
		st.scrollY = hdtClamp(st.scrollY+float32(st.z6cb.press/2)*z6PageStep(st.viewH), 0, st.maxY)
	}
	st.scrolled()
}

// z6cbTick fires the held part's repeats due at now (the layout's).
func (st *hdtScreenState) z6cbTick(c *ui.Context) {
	now := c.Now()
	if st.z6cb.press != 0 && st.z6cb.next.IsZero() {
		st.z6cb.next = now.Add(z6cbDelay)
	}
	for st.z6cb.press != 0 && !now.Before(st.z6cb.next) {
		st.z6cbFire()
		st.z6cb.next = st.z6cb.next.Add(z6cbRepeat)
	}
	if st.z6cb.press != 0 {
		c.After(st.z6cb.next.Sub(now))
	}
}

// z6cbRelease ends a press on an arrow or the track.
func (st *hdtScreenState) z6cbRelease() bool {
	if st.z6cb.press == 0 {
		return false
	}
	st.z6cb = z6cb{at: st.z6cb.at}
	return true
}

// z6cbDrag follows the classic thumb's drag to y.
func (st *hdtScreenState) z6cbDrag(y float32) {
	_, l := st.z6cbThumb(st.viewH)
	if travel := st.viewH - 2*(z6cbArrow+z6cbEnds) - l; travel > 0 {
		st.scrollY = hdtClamp((y-z6cbArrow-z6cbEnds-st.barS.grab)/travel*st.maxY, 0, st.maxY)
	}
	st.scrolled()
}

// z6cbPaint paints the classic bar into the gutter of r.
func z6cbPaint(pt *ui.Painter, p *theme.Palette, st *hdtScreenState, r ui.Rect) {
	if st.maxY <= 0 {
		return
	}
	base, hot := p.Scrollbar, ui.RGB(90, 90, 90)
	if p.Dark {
		hot = ui.RGB(189, 185, 187)
	}
	gx := r.X + r.W - z6cbGutter
	at := st.z6cb.at
	in := st.hovered && at.X >= st.viewW-z6cbGutter
	s, l := st.z6cbThumb(r.H)
	thumb := base
	if st.barS.dragging || in && at.Y >= s && at.Y <= s+l && st.z6cb.press == 0 {
		thumb = hot
	}
	pt.Fill(ui.Rect{X: gx + z6cbThumbIn, Y: r.Y + s, W: z6cbThumbW, H: l}, thumb, z6cbThumbW/2)
	apex := float32(2.5)
	if runtime.GOOS == "linux" {
		apex = 3.5
	}
	for _, dir := range [2]int{-1, 1} {
		live := (dir < 0 && st.scrollY > 0) || (dir > 0 && st.scrollY < st.maxY)
		c := base
		on := in && ((dir < 0 && at.Y < z6cbArrow) || (dir > 0 && at.Y >= r.H-z6cbArrow))
		if live && (st.z6cb.press == dir || on && st.z6cb.press == 0) {
			c = hot
		}
		z6cbTriangle(pt, gx+z6cbArrow/2, r.Y, r.H, apex, dir, c)
	}
}

// z6cbTriangle fills an arrow pointing up (dir −1, at the top of a box
// from y, h tall) or down (at its bottom), one device row at a time.
func z6cbTriangle(pt *ui.Painter, cx, y, h, apex float32, dir int, c ui.Color) {
	const base, half = 7, z6cbThumbW / 2
	row := 1 / max(pt.Scale(), 1)
	for d := apex; d < base; d += row {
		w := half * (d + row/2 - apex) / (base - apex)
		ry := y + d
		if dir > 0 {
			ry = y + h - d - row
		}
		pt.Fill(ui.Rect{X: cx - w, Y: ry, W: 2 * w, H: row}, c, 0)
	}
}

// The macOS overlay thumb widens when the pointer takes it (Chromium 151
// on mac1, z6-out/q1/out3): about 100ms on, it steps 2px out from the
// edge and grows from 6 to 9 over the next 200ms.
const (
	z6WideDelay = 100 * time.Millisecond
	z6WideDur   = 200 * time.Millisecond
)

// z6WideW is the hovered overlay thumb's width and inset at the painter's now, for
// a hover begun at from.
func z6WideW(pt *ui.Painter, from time.Time) (w, in float32) {
	if from.IsZero() {
		return hdtBarWideW, hdtBarWideIn
	}
	since := pt.Now().Sub(from)
	if since < z6WideDelay {
		pt.After(z6WideDelay - since)
		return hdtBarW, hdtBarInset
	}
	if since >= z6WideDelay+z6WideDur {
		return hdtBarWideW, hdtBarWideIn
	}
	pt.AnimationFrame()
	return hdtBarW + (hdtBarWideW-hdtBarW)*float32(since-z6WideDelay)/float32(z6WideDur), hdtBarWideIn
}
