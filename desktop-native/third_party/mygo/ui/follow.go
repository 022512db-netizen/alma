package ui

import "time"

// alma patch: drawings that follow the pointer anywhere in the window, as
// eyes looking at it.

// followRate is how often a drawing following the pointer is painted again
// at most while the pointer moves.
const followRate = 30

// pointerFollow holds the engine's state for FollowPointer.
type pointerFollow struct {
	// at is the time of the last frame that painted a drawing following
	// the pointer: the pointer's moves paint it again only while that frame
	// is the last.
	at time.Time
	// quiet tells that the last frame asked for no other: nothing moves
	// and no frame built anew waits, so one that only paints again may
	// come without hiding a change of the view.
	quiet bool
	// due is when the frame followMoved asked for comes.
	due time.Time
}

// Pointer returns where the pointer is in the space of the box Draw
// passes, and whether it is over the window.
func (p *Painter) Pointer() (x, y float32, in bool) {
	x, y = p.rt.pointerX, p.rt.pointerY
	if p.transform.Set {
		if m, ok := p.transform.Inverse(); ok {
			x, y = m.Point(x, y)
		}
	}
	return x, y, p.rt.pointerIn
}

// FollowPointer asks for the drawing to be painted again, without building
// the view, when the pointer moves anywhere over the window or leaves it,
// at most followRate times a second. Call it in every frame while the
// drawing follows the pointer.
func (p *Painter) FollowPointer() {
	p.rt.follow.at = p.rt.c.now
	p.asks()
}

// followMoved has the drawings that follow the pointer painted again after
// it moved.
func (rt *engine) followMoved() {
	f := &rt.follow
	if rt.inFrame || f.at.IsZero() || !f.at.Equal(rt.c.now) {
		return
	}
	if !f.due.IsZero() && rt.repaintDue.Equal(f.due) {
		// The frame asked for still waits: the event took it for one
		// built anew (event), as nothing else asked for one since.
		rt.redraw = true
		return
	}
	if !f.quiet {
		// A frame built anew comes, or something moves: its frames paint
		// the drawing too.
		return
	}
	at := f.at.Add(time.Second / followRate)
	if now := rt.now(); at.Before(now) {
		at = now
	}
	f.quiet, f.due = false, at
	rt.redraw, rt.repaintDue = true, at
	rt.host.repaintTimer(at)
}
