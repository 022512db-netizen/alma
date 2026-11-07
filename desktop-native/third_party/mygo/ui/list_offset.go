package ui

// Offset returns the scroll offset the list laid out at in the last frame,
// as Visible does its rows: what a title bar that shows a shadow once the
// content moved under it reads. A frame that changes it builds another,
// for what read it.
func (s *ListState) Offset() float64 {
	s.read = true
	return s.wroteY
}

// ScrollBy moves the list's place by dy DIPs from where the last frame laid
// it out (down for dy above 0), keeping the rows it shows: what keeps a
// header in place while the row it pins over shrinks. It stops following
// the end.
func (s *ListState) ScrollBy(dy float64) {
	s.inset += dy
	s.following = false
}
