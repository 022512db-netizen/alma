package app

// The file preview's quote popup closes as FilePreview.tsx's does: on a
// mousedown outside the preview's scroll container, or on a mouseup that
// leaves the selection collapsed. A new drag started inside the preview
// keeps it until that drag's mouseup, where the new selection (or none)
// decides.

import "github.com/egoist/mygo/ui"

var x1QuotePress = map[*App]bool{}

// x1QuotePressIn reports whether the press PressedOutside saw on pop
// landed inside area (the preview's text area), and notes it for
// x1QuoteHeld.
func (a *App) x1QuotePressIn(pop ui.Element, left, top float32, area ui.Rect) bool {
	x, y, _ := pop.PointerPosition()
	x, y = x+left, y+top
	in := area.W > 0 && x >= area.X && x < area.X+area.W && y >= area.Y && y < area.Y+area.H
	x1QuotePress[a] = in
	return in
}

// x1QuoteHeld reports whether the popup stays through the current press:
// it began inside the preview and the pointer is still selecting.
func (a *App) x1QuoteHeld(c *ui.Context) bool {
	if !x1QuotePress[a] {
		return false
	}
	if _, ok := c.TextSelecting(); ok {
		return true
	}
	delete(x1QuotePress, a)
	return false
}

// x1QuoteFor reports whether a file quote rides composer key's submit:
// only a thread's (Chat.tsx reads fileQuoteAtom; Main.tsx, home, does not,
// and the quote waits there for the thread).
func (a *App) x1QuoteFor(key string) bool { return key != "" && a.tkHasQuote() }
