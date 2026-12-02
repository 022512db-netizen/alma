package app

import (
	"errors"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// PersonalNoticeActions.tsx: approve / decline under a personal-agent
// approval notice in the main conversation. Once decided the server
// rewrites the notice's metadata (message_updated, folded in through the
// ledger like any live write) and the row turns into a one-line status.

type d6NoticeLocal struct {
	busy bool
	err  string
}

// The notice sits in the assistant column (gap-2) under a paragraph with
// its own bottom space; the TSX's mt-3 / mt-2
// are measured from the text above it.
const (
	d6NoticeActionsMT = 3.6
	d6NoticeStatusMT  = 0.3
)

// d6RoutineChip is the line under a routine's reply in the conversation
// it was posted to: the routine's name, a click away from the run's own
// "⏰ Cron" thread, where the whole run (its tool calls, its full output)
// reads — the side thread is hidden from the sidebar, so without it the
// run could only be found by search (Discord: Taichi94). The phone shows
// the same as PersonalRoutineReply.
func (a *App) d6RoutineChip(c *ui.Context, p *theme.Palette, m *api.Message, streaming bool) {
	if streaming || m == nil {
		return
	}
	var meta api.D6NoticeMeta
	if !m.Metadata.Get("personal", &meta) || meta.Type != "routine" || meta.ThreadID == "" || meta.ThreadID == m.ThreadID {
		return
	}
	label := "Cron: " + meta.Title
	if meta.Title == "" {
		label = i18n.T("settings.personal.kind.routine", "Routine")
	}
	// In a row, so the chip is as wide as its label, not the column.
	ui.Row(c.Key("d6-routine-row-"+m.ID)).FillWidth().Margin(3.25, 0, 0, 0).Children(func() {
		b := ui.ButtonBase(c.Key("d6-routine-"+m.ID)).Padding(3.25, 8.125).Gap(4.875).Radius(radiusMd).
			Border(1, p.Border.Alpha(0.7)).AlignItems(ui.Center).Label(label)
		fg := p.MutedForeground
		if b.Hovered() {
			b.Background(p.Muted)
			fg = p.Foreground
		}
		b.Children(func() {
			ui.Icon(c, pjiAlarmClock).Size(11.375, 11.375).TextColor(p.MutedForeground)
			ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(fg).NoWrap()
		})
		if b.Clicked() {
			a.navigate(meta.ThreadID)
		}
	})
}

// d6NoticeActions renders under an assistant message whose
// metadata.personal is an approval, when it is not streaming.
func (a *App) d6NoticeActions(c *ui.Context, p *theme.Palette, m *api.Message, streaming bool) {
	if streaming || m == nil {
		return
	}
	var meta api.D6NoticeMeta
	if !m.Metadata.Get("personal", &meta) || meta.Type != "approval" || meta.ApprovalID == "" {
		return
	}
	T := i18n.T
	if meta.Status != "" && meta.Status != "pending" {
		label := T("personal.notice.expired", "This request expired.")
		switch meta.Status {
		case "approved":
			label = T("personal.notice.approved", "Approved. The run is continuing.")
		case "denied":
			label = T("personal.notice.denied", "Declined.")
		}
		mt := float32(d6NoticeStatusMT)
		if a.y2NoticeDetails(c, p, meta.ApprovalID, meta.Action, d6NoticeStatusMT) { // y2_notice.go: 6e14bf08
			mt = 0 // mt-2, less the column's gap-2
		}
		ui.Text(c.Key("d6-notice-status-"+meta.ApprovalID), label).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).
			Margin(mt, 0, 0, 0)
		return
	}
	mt := float32(d6NoticeActionsMT)
	if a.y2NoticeDetails(c, p, meta.ApprovalID, meta.Action, d6NoticeStatusMT) { // y2_notice.go: 6e14bf08
		mt = 3.25 // mt-3, less the column's gap-2
	}
	row := ui.Row(c.Key("d6-notice-"+meta.ApprovalID)).AlignItems(ui.Center).Gap(6.5).Margin(mt, 0, 0, 0)
	st := ui.Local(row, d6NoticeLocal{}, func() d6NoticeLocal { return d6NoticeLocal{} })
	row.Children(func() {
		decide := func(decision string) {
			client := a.client
			if client == nil || st.busy {
				return
			}
			st.busy, st.err = true, ""
			id := meta.ApprovalID
			go func() {
				_, err := client.PersonalDecide(a.ctx, id, decision)
				a.update(func() {
					st.busy = false
					if err != nil {
						st.err = d6ErrText(err)
					}
				})
			}()
		}
		if d6SmButton(c.Key("approve"), p, btnPrimary, T("personal.notice.approve", "Approve"), st.busy).Clicked() {
			decide("approve")
		}
		if d6SmButton(c.Key("deny"), p, btnOutline, T("personal.notice.deny", "Decline"), st.busy).Clicked() {
			decide("deny")
		}
		if st.err != "" {
			ui.Text(c, st.err).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive).Shrink(1).MinWidth(0)
		}
	})
}

// d6ErrText is err.message: the server's error text ("Already approved").
func d6ErrText(err error) string {
	var ae *api.Error
	if errors.As(err, &ae) && ae.Message != "" {
		return ae.Message
	}
	return err.Error()
}
