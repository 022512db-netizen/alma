package app

// ActivitySegment's settle stops on a wheel anywhere in the window
// (window.addEventListener('wheel', stop, true)), not only over the
// segment: the wheel over another row of the thread, or over the turn
// timeline's rail, ends the hold at once too, so the list scrolls without
// the anchor pulling it back.

import "github.com/egoist/mygo/ui"

// z5ActWheel has a wheel over el end the activity segment's anchor while
// one is held, and a glide to a message (cz_jump.go) while one is on its
// way. The handler is set only then: one above text makes it a control's,
// unselectable.
func (a *App) z5ActWheel(el ui.Element) ui.Element {
	if a.w5().act.anchor.key == "" && !a.czGliding() {
		return el
	}
	el.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputScroll {
			a.z5ActAnchorStop()
			a.czGlideEnd() // cz_jump.go: the reader takes over from a glide
		}
		return false
	})
	return el
}

// z5ActAnchorStop ends the held anchor.
func (a *App) z5ActAnchorStop() {
	a.w5().act.anchor = w5ActAnchor{}
}

// z5ActHold holds the anchored segment's top at target (window DIPs, as
// Bounds read it) in the frame that lays the toggle out (ui.ListState.Hold),
// rather than one frame later through ScrollBy.
func z5ActHold(list *ui.ListState, root ui.Element, target float32) {
	lb, b := root.LayoutBounds(), root.Bounds()
	list.Hold(root, target+lb.Y-b.Y)
}
