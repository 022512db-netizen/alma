package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ux24ReplyButton is Reply among a message's hover actions (T3Code
// #33124): until now it hid in the right-click menu, which nobody finds.
// It does what that menu's Reply does: the composer quotes the message
// and takes focus.
func (a *App) ux24ReplyButton(c *ui.Context, p *theme.Palette, ts *threadState, m *api.Message, g ghostIcon) {
	if ts == nil || ts.data == nil || a.msgEditing(ts.id) == m.ID || a.mp.smoke[m.ID] != nil {
		return
	}
	if ms := ts.data.Messages; a.generating[ts.id] && len(ms) > 0 && ms[len(ms)-1].ID == m.ID {
		return // still streaming
	}
	if n3aBuildReplyTo(ts.id, m, "") == nil {
		return
	}
	if g.build(c.Key("ux24-reply"), p, n3aIcReply, i18n.T("chat.reply.action", "Reply")).Clicked() {
		a.ux24Reply(ts, m.ID)
	}
}

// ux24Reply quotes message id in ts's composer, as the menu's Reply does.
func (a *App) ux24Reply(ts *threadState, id string) {
	cur := indexOf(ts.data.Messages, id)
	if cur < 0 {
		return
	}
	m := &ts.data.Messages[cur]
	if rt := n3aBuildReplyTo(ts.id, m, n3aPlainText(m)); rt != nil {
		s := a.n3aS()
		s.pending[ts.id] = rt
		s.focus[ts.id] = true
	}
}
