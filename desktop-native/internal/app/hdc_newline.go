package app

// The New line in an agent's chat: opened again after the agent wrote
// more, the chat marks where what you have not read begins, as Slack's
// and T3Code's unread divider. It stays where it was put while the pane is
// open, and goes when you write to the agent or open the pane again.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdcSeenAt is when the pane was last looked at, in Unix ms; 0 is never.
var hdcSeenAt = func(a *App, hostID, paneID string) int64 {
	if a.hds.reg == nil {
		return 0
	}
	return a.hds.reg.Activity(hostID).State().Seen[paneID]
}

// hdcNewArrive notes the pane being opened, before it is marked read.
func (a *App) hdcNewArrive(sel *hdcSel, ps *hdcPaneSt) {
	g := a.hdg()
	if g.seenHost == sel.HostID && g.seenPane == sel.Pane.ID {
		return
	}
	ps.newSince = hdcSeenAt(a, sel.HostID, sel.Pane.ID)
	ps.newID, ps.newPut = "", false
}

// hdcNewPlace puts the line, once the transcript is in: above the first
// item after the last look, when something read is above it.
func hdcNewPlace(ps *hdcPaneSt, items []herdr.ChatItem) {
	if ps.newPut || len(items) == 0 {
		return
	}
	ps.newPut = true
	if ps.newSince <= 0 {
		return
	}
	since := time.UnixMilli(ps.newSince)
	for i, it := range items {
		if !it.Time.IsZero() && it.Time.After(since) {
			if i > 0 && it.Kind != herdr.KindUser {
				ps.newID = it.ID
			}
			return
		}
	}
}

// hdcNewIn reports whether the line goes above group g.
func hdcNewIn(ps *hdcPaneSt, g []herdr.ChatItem) bool {
	if ps.newID == "" {
		return false
	}
	for _, it := range g {
		if it.ID == ps.newID {
			return true
		}
	}
	return false
}

// hdcNewLine is the line: a quiet hairline, New at its end.
func hdcNewLine(c *ui.Context, p *theme.Palette) {
	col := p.MutedForeground
	ui.Row(c.Key("hdc-new")).AlignItems(ui.Center).Gap(6.5).Children(func() {
		ui.Box(c).Height(1).Grow(1).Background(p.Border)
		ui.Text(c, i18n.T("herdr.chat.newLine", "New")).FontSize(11).LineHeight(1.2).FontWeight(500).TextColor(col)
	})
}
