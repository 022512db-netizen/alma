package app

// Next up (iOS NextUpBar): a chat opened from the queue — blocked, or done
// and waiting to be read — once answered (neither working nor blocked any
// more) offers the next one in the queue above the composer: "Next up ●
// title ↓". A click, or ⌥⌘↓ while it shows, opens it; nothing jumps by
// itself.

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

var (
	hdcNextUpIn  = ui.Animation{Duration: hdcEnterD, Ease: hdcEaseOut}
	hdcNextUpOut = ui.Animation{Duration: hdcLeaveD, Ease: hdcEaseOut}
)

// hdcNextUpPick is the chat the bar offers for pane: the first in the
// queue in another tab, once the pane, opened blocked or done, is neither
// working nor blocked.
func hdcNextUpPick(from bool, pane herdr.Pane, list []herdr.Conversation) (herdr.Conversation, bool) {
	if !from || pane.AgentStatus == herdr.StatusWorking || pane.AgentStatus == herdr.StatusBlocked {
		return herdr.Conversation{}, false
	}
	return hdsNextUp(list, pane.TabID)
}

// hdcNextUpOpened notes the pane on screen; the first frame it shows,
// whether it came from the queue. A pane left and come back to (no frame
// drew it for a while) is opened anew.
func (a *App) hdcNextUpOpened(key string, pane herdr.Pane, now time.Time) {
	s := &a.hds
	gap := now.Sub(s.nuAt) > 500*time.Millisecond
	s.nuAt = now
	if s.nuKey == key && !gap {
		return
	}
	s.nuKey = key
	s.nuFrom = pane.Agent != "" && (pane.AgentStatus == herdr.StatusBlocked || pane.AgentStatus == herdr.StatusDone)
}

// hdcNextUp is the bar, in the chat's bottom column above the bars.
func (a *App) hdcNextUp(c *ui.Context, p *theme.Palette, ps *hdcPaneSt) {
	s := &a.hds
	s.nuOn = false
	if ps.sel == nil {
		return
	}
	sel := a.hdsSelected()
	if sel.Host == nil || sel.Store == nil || sel.Activity == nil || sel.Host.ID != ps.sel.HostID {
		return
	}
	snap := sel.State.Snapshot
	pane := snap.FindPane(ps.sel.Pane.ID)
	if pane == nil {
		return
	}
	a.hdcNextUpOpened(ps.key, *pane, time.Now())
	act := sel.Activity.State()
	cv, ok := hdcNextUpPick(s.nuFrom, *pane, herdr.Conversations(snap, &act, ""))
	if !ok {
		return
	}
	s.nuOn = true
	open := func() { a.hdsOpenPane(sel.Host.ID, cv.Pane.ID) }
	if !a.pal.open && a.palKey(c, "nextTurn") { // ⌥⌘↓ unless rebound; hdcTurnKeys steps aside while this shows
		open()
	}
	// It makes room as it comes and closes up as it goes.
	wrap := ui.Column(c.Key("hdc-next-up")).FillWidth().Shrink(0).Padding(0, 0, 6, 0).
		Transition(ui.ElementTransition{Duration: hdcEnterD, Ease: hdcEaseOut, Size: true,
			Enter: &ui.Motion{Collapse: true, Y: 6, Animation: &hdcNextUpIn},
			Exit:  &ui.Motion{Collapse: true, Animation: &hdcNextUpOut}})
	wrap.Children(func() {
		title := cv.Title
		label := i18n.T("herdr.nextUp", "Next up")
		b := ui.ButtonBase(c.Key("btn:"+cv.RowID())).FillWidth().Height(36).Radius(18).Padding(0, 14, 0, 12).Gap(8).
			AlignItems(ui.Center).Label(label + ": " + title).BackdropBlur(12).TransformOrigin(.5, .5)
		bg, hbg, ring := p.Popover.Alpha(.9), p.Popover, p.Border.Alpha(.7)
		shadow := ui.RGBA(0, 0, 0, .12)
		if p.Dark {
			bg, hbg, ring = p.Muted.Alpha(.9), p.Muted, p.Input.Alpha(.7)
			shadow = ui.RGBA(0, 0, 0, .45)
		}
		if b.Hovered() {
			bg = hbg
		}
		b.Background(bg).Border(1, ring).Shadow(0, 2, 10, 0, shadow).Transition(colorFade(150 * time.Millisecond))
		k := b.AnimateWith(scaleKey{}, 1-.03*boolf(b.Pressed()), 120*time.Millisecond, twEaseOut)
		b.Scale(k, k)
		b.Children(func() {
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(p.MutedForeground).NoWrap().Shrink(0)
			status := cv.Pane.AgentStatus
			if status != herdr.StatusBlocked {
				status = herdr.StatusDone
			}
			hdsStatusDot(c, p, status)
			a.hdsTitleFont(ui.Text(c, title), title).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).
				Grow(1).Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…")
			ui.Icon(c, cviArrowDown).Size(13, 13).Shrink(0).TextColor(p.MutedForeground)
		})
		if b.Clicked() {
			open()
		}
	})
}
