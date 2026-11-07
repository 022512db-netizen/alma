package ui

// WindowFocused reports whether the window has the keyboard focus: false
// while the user works in another app or window. A view that reads it is
// built again when it changes, so busy decorations can rest while the
// window sits in the background.
func (c *context) WindowFocused() bool { return c.rt.windowFocus() }
