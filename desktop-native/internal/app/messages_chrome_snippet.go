package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const msgSnipKey = "msg-chrome-snippet"

// msgSnippetDialog is the toolbar's own SelectionSnippetDialog, used
// while msgOpenSnippet is not set: name the selection, then save it as a
// snippet reference and mention it in the composer.
type msgSnippetDialog struct {
	open                  bool
	pres                  presence
	text, threadID, msgID string
	title                 string
	busy, focus           bool
}

// msgChromeSnippetDialog draws the dialog: a name input (80 characters
// at most), the selection's first three lines, and Cancel / Create.
func (a *App) msgChromeSnippetDialog(c *ui.Context, p *theme.Palette) {
	d := &a.msgChrome().snip
	if !d.open && !d.pres.was {
		return
	}
	closeFn := func() {
		if !d.busy {
			d.open = false
		}
	}
	create := func() {
		if d.busy {
			return
		}
		a.msgCreateSnippet(d)
	}
	a.mxSnippetDialog(c, p, d, closeFn, create)
}

// msgCreateSnippet is the dialog's onConfirm: createSnippetReference, then
// the mention token in the source thread's draft.
func (a *App) msgCreateSnippet(d *msgSnippetDialog) {
	client, ctx := a.client, a.ctx
	if client == nil {
		return
	}
	text, threadID, msgID, title := d.text, d.threadID, d.msgID, strings.TrimSpace(d.title)
	name := title
	if name == "" {
		r := []rune(strings.SplitN(text, "\n", 2)[0])
		if len(r) > 40 {
			r = r[:40]
		}
		name = string(r)
	}
	label := cmpRefLabel(name)
	src := a.w5SnipSource(text, msgID, threadID) // w5_select.go: sourceThreadId ?? threadId
	d.busy = true
	go func() {
		snip, err := client.MsgCreateSnippet(ctx, src, msgID, text, title) // w5: src
		a.update(func() {
			d.busy = false
			if err != nil {
				a.showError(msgErrText(err))
				return
			}
			d.open = false
			a.msgInsertRef(threadID, label, snip.URI)
			a.showSuccess(i18n.T("references.actions.snippetCaptured", "Snippet saved"), "")
		})
	}()
}
