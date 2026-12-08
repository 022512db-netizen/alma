package ui

// Metrics returns the list's scroll offset, the height of its content and
// the height it shows, as last laid out: what a debug overlay showing where
// a chat is scrolled reads. Unlike Offset, reading it asks for no frame.
func (s *ListState) Metrics() (offset, content, viewport float64) {
	return s.wroteY, s.contentSize, s.viewSize
}

// RowOffset returns how far the list would scroll from where the last
// frame laid it out to show row at its top, as the heights known put it
// (measured, or estimated for rows not laid out yet): what a glide to a
// row steps through with ScrollBy. It is measured from the row the place
// starts from, so a change in the estimate for the rows above both, as
// more rows are measured, moves neither; an offset from the top (the
// Offset) moves with it. Reading it asks for no frame.
func (s *ListState) RowOffset(row int) float64 {
	hs := &s.heights
	return hs.top(row, s.gap) - hs.top(s.anchor, s.gap) - s.inset
}
