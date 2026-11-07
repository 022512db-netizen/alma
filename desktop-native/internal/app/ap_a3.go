package app

import "github.com/egoist/mygo/ui"

// apA3PptKeys is PptxPreview's window keydown: Right/Down go to the next
// slide, Left/Up to the previous one, unless a text field has the keys.
func apA3PptKeys(c *ui.Context, pp *apPpt, total int) {
	if total == 0 || c.TextFocused() {
		return
	}
	if c.Shortcut(0, ui.KeyRight) || c.Shortcut(0, ui.KeyDown) {
		pp.cur = min(total-1, pp.cur+1)
	}
	if c.Shortcut(0, ui.KeyLeft) || c.Shortcut(0, ui.KeyUp) {
		pp.cur = max(0, pp.cur-1)
	}
}
