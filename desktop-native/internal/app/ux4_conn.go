package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// When the socket to the Alma server drops after it was up, the chat says
// so — a small "Reconnecting…" pill under the top bar — instead of turns
// that silently never start. A blip shorter than ux4ConnGrace shows
// nothing.

var (
	ux4ConnGrace    = 1500 * time.Millisecond
	ux4ConnEscalate = 10 * time.Second
)

type ux4State struct {
	was    bool      // connected at the last frame
	ever   bool      // connected at some point this session
	lostAt time.Time // when it dropped
}

// ux4Lost: the connection dropped longer than the grace ago.
func (a *App) ux4Lost(now time.Time) bool {
	s := &a.ux4
	switch {
	case a.connected:
		s.ever, s.was = true, true
		return false
	case s.was: // just dropped
		s.was, s.lostAt = false, now
		time.AfterFunc(ux4ConnGrace+10*time.Millisecond, func() { a.update(func() {}) })
	}
	return s.ever && a.client != nil && a.backendErr == "" && now.Sub(s.lostAt) >= ux4ConnGrace
}

func (a *App) ux4ConnBanner(c *ui.Context, p *theme.Palette) {
	now := time.Now()
	if !a.ux4Lost(now) {
		return
	}
	downFor := now.Sub(a.ux4.lostAt)
	escalated := downFor >= ux4ConnEscalate
	// Graceful degradation + liveness: once disconnected past ux4ConnEscalate,
	// show honest elapsed time and a clickable Retry control that kicks the
	// socket out of backoff immediately.
	if escalated {
		c.After(time.Second - downFor%time.Second + 10*time.Millisecond)
	} else {
		c.After(ux4ConnEscalate - downFor + 10*time.Millisecond)
	}
	ui.Row(c.Key("ux4Conn")).Absolute().Top(52).Left(0).Right(0).Justify(ui.Center).PassThrough().Children(func() {
		pill := ui.Row(c).Gap(6.5).AlignItems(ui.Center).Padding(4.875, 11.375).Radius(999).
			Background(p.Card).Border(1, p.Border).Shadow(0, 4, 16, -6, p.CardShadow)
		pill.Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: hdcEaseOut,
			Enter: &ui.Motion{Y: -4, Scale: .95}, Exit: &ui.Motion{Scale: .95}})
		pill.Children(func() {
			ui.Spinner(c).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
			label := i18n.T("chat.reconnecting", "Reconnecting…")
			if escalated {
				secs := int(downFor / time.Second)
				label = i18n.T("chat.reconnectingElapsed", "Reconnecting · {{n}}s", "n", secs)
			}
			ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).FontWeight(500).FontFeatures("tnum").TextColor(p.MutedForeground)
			if escalated && a.socket != nil {
				retryLbl := i18n.T("chat.loadRetry", "Retry")
				btn := ui.ButtonBase(c.Key("ux4-retry")).Padding(1, 6).Radius(999).Border(1, p.Border).Label(retryLbl)
				if btn.Hovered() {
					btn.Background(p.Muted)
				}
				btn.Children(func() {
					ui.Text(c, retryLbl).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.Foreground)
				})
				if btn.Clicked() {
					a.socket.Kick()
				}
			}
		})
	})
}
