package ui

import "math"

// listHold is an element of a list's rows that the list keeps in place in
// the frame Hold was called in.
type listHold struct {
	el    Element
	y     float32
	frame uint64
	busy  bool
}

// Hold keeps el, an element inside one of the list's rows, with its top at
// window y (as LayoutBounds reads it) in this frame: once the rows are laid
// out, the list moves its place by as much as they moved el, within what
// it can scroll, and lays out again before anything paints. What a
// disclosure toggled in a row uses to keep its header where the click was,
// in the frame that lays out the toggle rather than the next (ScrollBy
// moves from the last frame's layout). It lasts the frame it is called in;
// el is not inside a scroll container of its own.
func (s *ListState) Hold(el Element, y float32) {
	n := el.lookup()
	if n == nil {
		return
	}
	s.hold = listHold{el: el, y: y, frame: n.c.rt.frame}
}

// layoutHold applies Hold once layoutList laid the rows out at w×h.
func (e *node) layoutHold(w, h float32) {
	f := e.list
	s := f.s
	hd := &s.hold
	if hd.busy || hd.frame != e.c.rt.frame || !e.hasState() {
		return
	}
	n := hd.el.lookup()
	y := float32(0)
	for n != nil && n.parent != e {
		y += n.y
		n = n.parent
	}
	if n == nil || !n.listRow {
		return
	}
	y += n.y
	dy := float64(y - (hd.y - e.st.y))
	if math.Abs(dy) < 0.5 {
		return
	}
	row := -1
	for _, r := range f.rows {
		if r.e == n {
			row = r.i
		}
	}
	if row < 0 {
		return
	}
	s.req = listRequest{set: true, offset: true, hint: true, row: row, y: s.wroteY + dy}
	hd.busy = true
	e.layoutList(w, h)
	hd.busy = false
}
