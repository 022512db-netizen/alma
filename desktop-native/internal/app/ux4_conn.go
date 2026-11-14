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

var ux4ConnGrace = 1500 * time.Millisecond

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
	if !a.ux4Lost(time.Now()) {
		return
	}
	ui.Row(c.Key("ux4Conn")).Absolute().Top(52).Left(0).Right(0).Justify(ui.Center).PassThrough().Children(func() {
		pill := ui.Row(c).Gap(6.5).AlignItems(ui.Center).Padding(4.875, 11.375).Radius(999).
			Background(p.Card).Border(1, p.Border).Shadow(0, 4, 16, -6, p.CardShadow)
		pill.Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: hdcEaseOut,
			Enter: &ui.Motion{Y: -4, Scale: .95}, Exit: &ui.Motion{Scale: .95}})
		pill.Children(func() {
			ui.Spinner(c).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
			ui.Text(c, i18n.T("chat.reconnecting", "Reconnecting…")).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.MutedForeground)
		})
	})
}
