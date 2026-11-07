package ui

// Sticky pins the element top DIPs below the top edge of the nearest
// scroll container around it while its parent scrolls past that edge, as
// CSS's position: sticky; top: <top>. It stays within its parent's
// content box: once the parent's bottom reaches it, it leaves with the
// parent. It paints, and takes the pointer, in its place among its
// siblings, so a sticky header meant to cover what scrolls under it comes
// after that content (a Reverse column puts it back on top).
func (e *node) Sticky(top float32) *node {
	e.sticky, e.stickyTop = true, top
	return e
}

// stickyShift returns how far down place moves a sticky element from
// where the flow put it: e.y is in the window, as are its ancestors'.
func (e *node) stickyShift() float32 {
	p := e.parent
	if p == nil {
		return 0
	}
	var s *node
	for a := p; a != nil; a = a.parent {
		if a.scrolls() {
			s = a
			break
		}
	}
	if s == nil {
		return 0
	}
	edge := s.y + s.border[0] + e.stickyTop
	if e.y >= edge {
		return 0
	}
	limit := p.y + p.h - p.border[2] - p.pad[2] - e.h
	return max(0, min(edge, limit)-e.y)
}
