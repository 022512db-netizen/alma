package ui

// Metrics returns the list's scroll offset, the height of its content and
// the height it shows, as last laid out: what a debug overlay showing where
// a chat is scrolled reads. Unlike Offset, reading it asks for no frame.
func (s *ListState) Metrics() (offset, content, viewport float64) {
	return s.wroteY, s.contentSize, s.viewSize
}
