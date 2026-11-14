package ui

// StrayText returns the text typed since the last frame where nothing
// took it: no field had the keyboard focus, or the focus was in text
// that only selects. A view can send it on to the field it belongs in,
// as a chat sends typing in its messages to its composer; once read, the
// frame's text is gone. It is empty behind a dialog.
func (c *context) StrayText() string {
	if !c.insideModal() || c.inert {
		return ""
	}
	s := c.rt.stray
	c.rt.stray = ""
	return s
}

// strayText keeps text that editEvent found nothing to take.
func (rt *engine) strayText(ev editEvent) {
	if ev.kind != editInsert || ev.text == "" || !rt.windowFocus() {
		return
	}
	s := rt.states[rt.focused]
	if s != nil && (s.editor == nil || s.flags&flagEditable != 0) {
		return // a control (a button takes Space) or a field has the keys
	}
	rt.stray += ev.text
	rt.requestFrame()
}
