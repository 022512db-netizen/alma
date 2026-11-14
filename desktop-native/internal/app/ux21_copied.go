package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// A control that copies and stays on screen says so itself, its icon a
// check and its label Copied for a moment, rather than a toast at the
// window's corner for something the eye is already on. Menus, which
// close, keep their toast: nothing else would say it worked.

const ux21CopiedFor = 2 * time.Second

// ux21Copy writes text to the clipboard as the control key's copy.
func (a *App) ux21Copy(c *ui.Context, key, text string) {
	c.WriteClipboard(text)
	a.copiedAt[key] = c.Now()
	c.After(ux21CopiedFor)
}

// ux21Copied reports whether key copied a moment ago.
func (a *App) ux21Copied(c *ui.Context, key string) bool {
	at := a.copiedAt[key]
	return !at.IsZero() && c.Now().Sub(at) < ux21CopiedFor
}
