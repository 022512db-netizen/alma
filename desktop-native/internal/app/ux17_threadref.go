package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Copy thread reference, after T3Code's thread.copyReference: ⌘⌥C puts
// the open thread on the clipboard as @[title](alma://thread/id), which a
// composer shows as the thread's chip when pasted and an agent reads as
// a pointer to the thread (the references skill).

// ux17ThreadRef is the reference to the thread id.
func (a *App) ux17ThreadRef(id string) string {
	title := ""
	if t := a.threadByID(id); t != nil {
		title = sbTitle(t)
	}
	return "@[" + cmpRefLabel(title) + "](alma://thread/" + a1EncodeSegment(id) + ")"
}

// ux17CopyThreadRef copies the open thread's reference.
func (a *App) ux17CopyThreadRef(c *ui.Context) {
	if a.current == "" {
		return
	}
	c.WriteClipboard(a.ux17ThreadRef(a.current))
	a.showSuccess(i18n.T("chat.threadReferenceCopied", "Thread reference copied"), "")
}
