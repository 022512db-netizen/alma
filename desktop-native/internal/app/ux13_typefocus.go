package app

import (
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// Type to focus, after T3Code's composerFocusRedirect: a click into the
// messages takes the focus from the composer, so what is typed or pasted
// next would go nowhere. It goes to the composer instead, which takes the
// focus with the caret after it.

// ux13Redirect sends the frame's stray typing, and a paste with nothing
// focused, to the composer of key.
func (a *App) ux13Redirect(c *ui.Context, key string, text *string, disabled bool) {
	if disabled || a.pal.open || a.qwQuickChat() {
		return
	}
	s := c.StrayText()
	if s == "" && !c.TextFocused() && c.Shortcut(ui.Cmd, ui.KeyV) {
		svc := c.Services()
		if a.cmpPaste(svc, key, "") { // files and images attach, as in the field
			a.ux13Focus(key, *text)
			return
		}
		s = svc.ReadClipboard()
	}
	if s == "" {
		return
	}
	*text += s
	a.ux13Focus(key, *text)
}

func (a *App) ux13Focus(key, text string) {
	k := key
	a.cmp.refFocus = &k
	a.cmp.caret, a.cmp.caretKey = utf8.RuneCountInString(text), key
}
