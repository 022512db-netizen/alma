package ui

// PointerMenu reports what a right-click where the pointer is would open
// by itself: the destination of the link there (LinkTarget), "" for none,
// and whether an element there has a menu of its own other than
// selectable text's: a text input's, or a ContextMenu on an element that
// is not Selectable. An app drawing its own menu over a region, as a chat
// message's, leaves those to theirs, as a page leaves links and inputs to
// the browser's.
func (c *Context) PointerMenu() (link string, own bool) {
	rt := c.runtime()
	if rt == nil {
		return "", false
	}
	chain := rt.hitChain(rt.pointerX, rt.pointerY)
	for _, id := range chain {
		if s := rt.states[id]; s != nil && s.linkURL != "" && s.flags&flagDisabled == 0 {
			link = s.linkURL
			break
		}
	}
	if s := rt.menuTarget(chain); s != nil {
		own = s.flags&flagEditable != 0 || s.flags&flagContextMenu != 0 && s.flags&flagSelectable == 0
	}
	return link, own
}
