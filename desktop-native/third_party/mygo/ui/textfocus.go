package ui

// TextFocused reports whether the keyboard focus is in an editable text
// field. A view's shortcuts without Cmd, Ctrl or Alt stand down there, as
// a web page's keydown handler skips INPUT, TEXTAREA and contentEditable
// targets, so that they do not take keys being typed. An element that
// takes text itself (TextCaret, as a terminal) counts, as xterm.js's
// hidden textarea does.
func (c *context) TextFocused() bool {
	s := c.rt.states[c.rt.focused]
	if s == nil {
		return false
	}
	if s.editor == nil {
		return s.input != nil && s.takesText
	}
	return s.flags&flagEditable != 0 && !s.editor.readOnly
}
