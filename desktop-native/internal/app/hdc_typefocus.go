package app

import (
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// Type to focus in herdr chat, as in Alma's own (ux13_typefocus.go, after
// T3Code's composerFocusRedirect): a click into the messages — to select
// a reply, open a tool card — takes the focus from the composer, so what
// is typed or pasted next went nowhere. It goes to the composer instead,
// which takes the focus with the caret after it. Files and images on the
// clipboard attach, as a paste in the box does.
func (a *App) hdcRedirect(c *ui.Context, ps *hdcPaneSt, d *hdcDraft) {
	if a.pal.open {
		return
	}
	s := c.StrayText()
	if s == "" && !c.TextFocused() && c.Shortcut(ui.Cmd, ui.KeyV) {
		if a.hdcPaste(ps, d, "") {
			d.focus = true
			return
		}
		s = c.Services().ReadClipboard()
	}
	if s == "" {
		return
	}
	d.text += s
	d.caret, d.focus = utf8.RuneCountInString(d.text), true
}
