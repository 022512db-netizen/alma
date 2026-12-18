package ui

import "time"

// Middle-button autoscroll (alma patch), as browsers have it on Windows
// and Linux: pressing the middle button over a scroll container and
// moving the pointer scrolls it, faster the farther the pointer is from
// where it went down, until the button is let go; a middle click that
// doesn't move leaves it scrolling with the pointer until the next press,
// Escape, a key, or the wheel. A small marker shows where it started.
//
// What takes the middle button of its own comes first: an element
// handling its input that takes the press (a terminal, a remote screen),
// one that reads MiddleClicked (a tab closing), and a link.

// autoscroll is the container the middle button scrolls, if id isn't 0.
type autoscroll struct {
	id uint64
	// ox, oy are where the button went down, in the window's DIPs.
	ox, oy float32
	// sticky marks a middle click that didn't move: the pointer goes on
	// scrolling without the button held.
	sticky bool
	// moved marks a press whose pointer left the dead zone around the
	// origin: letting go of the button stops then.
	moved bool
	// x, y tell which ways the container scrolls.
	x, y bool
	// last is the time of the last step.
	last time.Time
}

// autoscrollDead is how far the pointer goes from the origin, along each
// axis, before the content moves.
const autoscrollDead = 10

// autoscrollMarker is the radius of the marker at the origin.
const autoscrollMarker = 12

// autoscrollSpeed is how fast, in DIPs a second, the content scrolls with
// the pointer d DIPs from the origin along an axis: slowly near the
// marker, for reading as it goes by, and quickly far from it.
func autoscrollSpeed(d float32) float32 {
	e := abs32(d) - autoscrollDead
	if e <= 0 {
		return 0
	}
	v := min(e*6+e*e*0.03, 12000)
	if d < 0 {
		return -v
	}
	return v
}

// scrollsAlong reports which ways container s has content to scroll.
func scrollsAlong(s *state) (x, y bool) {
	if s == nil || s.flags&flagDisabled != 0 || s.vw <= 0 || s.vh <= 0 {
		return false, false
	}
	x = s.flags&flagScrollX != 0 && s.contentW > float64(s.w)+0.5
	y = s.flags&flagScrollY != 0 && s.contentH > float64(s.h)+0.5
	return x, y
}

// wantsMiddle reports whether element s asked for its middle clicks
// (MiddleClicked) as it was last built.
func wantsMiddle(s *state) bool { return s.middleAt != 0 && s.middleAt >= s.seen }

// autoscrollPress starts autoscroll for a press of the middle button at
// (x, y) over chain, the elements there innermost first, and reports
// whether it did: over a container with content to scroll, with nothing
// inside it at the pointer taking middle clicks or being a link.
func (rt *engine) autoscrollPress(chain []uint64, x, y float32) bool {
	if rt.pressed != nil || rt.drag != nil || rt.scrollDrag.st != nil {
		return false
	}
	for _, id := range chain {
		s := rt.states[id]
		if s == nil {
			continue
		}
		if wantsMiddle(s) || s.linkURL != "" {
			return false
		}
		if ax, ay := scrollsAlong(s); ax || ay {
			now := rt.now()
			rt.auto = autoscroll{id: id, ox: x, oy: y, x: ax, y: ay, last: now}
			if s.track != nil {
				s.track.glide = nil // the user takes over from ScrollTo
			}
			if l := s.list; l != nil {
				l.scrolled = false // and from the list's
			}
			s.wheel = nil
			rt.updateCursor()
			rt.requestFrame()
			return true
		}
	}
	return false
}

// endAutoscroll stops autoscroll, if it is going on.
func (rt *engine) endAutoscroll() {
	if rt.auto.id == 0 {
		return
	}
	rt.auto = autoscroll{}
	rt.updateCursor()
	rt.requestFrame()
}

// autoscrollRelease handles the middle button let go while autoscroll
// goes on: a press that moved stops, one that didn't stays on without
// the button.
func (rt *engine) autoscrollRelease() {
	if a := &rt.auto; !a.sticky && !a.moved {
		a.sticky = true
		return
	}
	rt.endAutoscroll()
}

// autoscrollMove follows the pointer moving to (x, y) while autoscroll
// goes on.
func (rt *engine) autoscrollMove(x, y float32) {
	a := &rt.auto
	if a.id == 0 {
		return
	}
	dx, dy := x-a.ox, y-a.oy
	if abs32(dx) > autoscrollDead || abs32(dy) > autoscrollDead {
		a.moved = true
	}
	if vx, vy := rt.autoscrollVelocity(); vx != 0 || vy != 0 {
		rt.requestFrame()
	}
	rt.updateCursor()
}

// autoscrollVelocity returns how fast autoscroll scrolls its container
// with the pointer where it is, in the window's DIPs a second.
func (rt *engine) autoscrollVelocity() (vx, vy float32) {
	a := &rt.auto
	if a.id == 0 {
		return 0, 0
	}
	if a.x {
		vx = autoscrollSpeed(rt.pointerX - a.ox)
	}
	if a.y {
		vy = autoscrollSpeed(rt.pointerY - a.oy)
	}
	return vx, vy
}

// autoscrolling reports whether autoscroll moves container s now, and
// whether it takes its content up, toward its start.
func (rt *engine) autoscrolling(s *state) (moving, up bool) {
	if s == nil || rt.auto.id != s.id {
		return false, false
	}
	vx, vy := rt.autoscrollVelocity()
	return vx != 0 || vy != 0, vy < 0
}

// stepAutoscroll scrolls the container of autoscroll by as much as the
// time since the last frame takes it at the pointer's speed.
func (rt *engine) stepAutoscroll(now time.Time) {
	a := &rt.auto
	if a.id == 0 {
		return
	}
	s := rt.states[a.id]
	if s == nil {
		// Its container is gone, as the page that showed it.
		rt.endAutoscroll()
		return
	}
	// A frame late after a pause, as the pointer coming out of the dead
	// zone, moves the content no more than a frame does.
	dt := min(float32(now.Sub(a.last).Seconds()), 0.05)
	a.last = now
	vx, vy := rt.autoscrollVelocity()
	if vx == 0 && vy == 0 {
		return
	}
	rt.animating = true
	if dt <= 0 {
		return
	}
	sx, sy := s.vector(rt.pointerX, rt.pointerY, vx*dt, vy*dt)
	scrollBy(s, sx, sy)
}

// paintAutoscroll paints the marker at the origin of autoscroll: a small
// disc with a hairline edge and an arrow each way the container scrolls,
// quiet over the content.
func (rt *engine) paintAutoscroll(p *Painter, w, h float32) {
	a := &rt.auto
	if a.id == 0 {
		return
	}
	savedTheme, savedClip, savedOpacity := p.theme, p.clip, p.opacity
	p.theme, p.clip, p.opacity = nil, Rect{0, 0, w, h}, 1
	t := p.Theme()
	const r = autoscrollMarker
	cx, cy := a.ox, a.oy
	p.FillCircle(cx, cy, r, t.Background.Alpha(0.94))
	hair := 1 / max(p.scale, 1)
	p.Stroke(Rect{cx - r, cy - r, 2 * r, 2 * r}, t.Border, r, hair)
	ink := t.TextMuted
	p.FillCircle(cx, cy, 1.5, ink)
	// Arrows: their tips 3 DIPs in from the edge, 5 wide and 3 deep.
	const in, half, deep = 3, 2.5, 3
	var path Path
	arrow := func(tx, ty, bx, by, px, py float32) {
		path.Reset()
		path.MoveTo(tx, ty).LineTo(bx+px, by+py).LineTo(bx-px, by-py).Close()
		p.FillPath(&path, ink)
	}
	if a.y {
		arrow(cx, cy-r+in, cx, cy-r+in+deep, half, 0)
		arrow(cx, cy+r-in, cx, cy+r-in-deep, half, 0)
	}
	if a.x {
		arrow(cx-r+in, cy, cx-r+in+deep, cy, 0, half)
		arrow(cx+r-in, cy, cx+r-in-deep, cy, 0, half)
	}
	p.theme, p.clip, p.opacity = savedTheme, savedClip, savedOpacity
}

// autoscrollCursor returns the cursor autoscroll shows: arrows the ways
// its container scrolls.
func (rt *engine) autoscrollCursor() Cursor {
	switch a := &rt.auto; {
	case a.x && a.y:
		return CursorMove
	case a.x:
		return CursorResizeEW
	}
	return CursorResizeNS
}
