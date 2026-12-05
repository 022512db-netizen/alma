package ui

import "strings"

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
	if s := rt.states[rt.focused]; s != nil {
		if s.editor != nil && s.flags&flagEditable != 0 {
			return // a field has the keys
		}
		// A control the focus was left on by a click (a button, a row):
		// it takes Space, and a list typing to select its rows takes the
		// letters. Other text is stray, as a focused button's is for the
		// web's composer focus redirect: kept here, what was typed after
		// clicking Back or a sidebar row went nowhere (alma patch).
		if s.editor == nil && (s.flags&flagTypeSelect != 0 || strings.TrimSpace(ev.text) == "") {
			return
		}
	}
	rt.stray += ev.text
	rt.requestFrame()
}
