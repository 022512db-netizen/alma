package ui

// DraggedValue returns the value of type T dragged within the window now
// (Element.Drag), wherever the pointer is, for targets that show they
// would take it before it reaches them.
func DraggedValue[T any](c *Context) (T, bool) {
	var zero T
	rt := c.runtime()
	if rt == nil {
		return zero, false
	}
	d := rt.drag
	if d == nil || d.canceled || d.native {
		return zero, false
	}
	v, ok := d.value.(T)
	return v, ok
}
