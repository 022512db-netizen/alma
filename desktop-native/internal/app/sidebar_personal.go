package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// sbPersonal is Alma's own conversation, the personal agent's main thread
// (/api/personal's threadId), pinned as a card above the sidebar's chats,
// as iOS's personalEntry is: in the Simple, Projects and GTD lists, out
// of the rows under it.
type sbPersonal struct {
	id    string // the main thread; "" when there is none
	asked bool
	stale bool // personal_state_changed: read it again
	ti    int  // its index in a.threads while it shows, else -1

	// The conversations that were main before (d6_persona.go).
	past      []api.D6PastThread
	pastIn    bool
	pastAt    time.Time
	pastStale bool
	busy      bool // a new main conversation or Make main is on its way
}

// sbPersonalFetch reads the main thread once connected, and again after
// the personal agent's state changed (a new main thread).
func (a *App) sbPersonalFetch() {
	s := &a.sb.pers
	if s.asked && !s.stale || a.client == nil || !a.connected {
		return
	}
	s.asked, s.stale = true, false
	client := a.client
	go func() {
		ov, err := client.PersonalOverview(a.ctx)
		if err != nil || ov == nil {
			return
		}
		id := ""
		if ov.ThreadID != nil {
			id = *ov.ThreadID
		}
		a.update(func() {
			if a.sb.pers.id != id {
				a.sb.pers.id = id
				a.sbTouch()
			}
		})
	}()
}

// sbPersonalCard is the card: Alma's face and name, the working spinner
// or the unread dot at its end; picked, hovered and pressed as a row is.
func (a *App) sbPersonalCard(c *ui.Context, p *theme.Palette) {
	ti := a.sb.pers.ti
	if ti < 0 || ti >= len(a.threads) || a.threads[ti].ID != a.sb.pers.id {
		return
	}
	id := a.sb.pers.id
	active := a.current == id
	menuOpen := a.sb.menu != nil && a.sb.menu.threadID == id
	name := i18n.T("personal.name", "Alma")
	card := ui.ButtonBase(c.Key("sbPersonal")).Shrink(0).Radius(radiusXl).Padding(6.5, 8.125).Gap(8.125).AlignItems(ui.Center).
		Margin(0, 0, 6.5, 0).Border(1, p.Border.Alpha(.5)).Label(name)
	switch {
	case active:
		card.Background(p.Secondary).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
	case menuOpen || card.Hovered():
		card.Background(p.Muted.Alpha(0.6))
	default:
		card.Background(p.Muted.Alpha(0.3))
	}
	card.Transition(colorFade(rowDuration))
	fg := p.SidebarForeground
	if active {
		fg = p.SecondaryFg
	}
	hdsBitmaps()
	card.Children(func() {
		if hdsAlmaBM != nil {
			ui.Image(c, hdsAlmaBM).Size(22, 22).Radius(6.5).Shrink(0)
		}
		ui.Text(c, name).Grow(1).TextAlign(ui.Start).MaxLines(1).FontSize(textSm).LineHeight(lhSm).FontWeight(600).TextColor(fg)
		switch {
		case a.generating[id]:
			p3ClockSpinner(c).FontSize(textXs).LineHeight(lhXs).MarginEnd(1.625)
		case a.unread[id] && !active:
			ui.Box(c).Size(6, 6).Radius(3).Background(a.ux26DotColor(p, id)).MarginEnd(1.625).Tooltip(a.ux26DotTip(id))
		}
	})
	if card.RightClicked() {
		b := card.Bounds()
		x, y, _ := card.PointerPosition()
		a.sbOpenMenu(id, b.X+x, b.Y+y)
	}
	if card.Clicked() && !active {
		a.ux21OpenRow(id)
	}
}
