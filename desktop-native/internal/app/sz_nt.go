package app

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// szNtPollInterval is how often the notifications panel looks for the
// pointer entering the card while the window lets clicks through. Electron
// forwards mouse moves to the page on macOS (no lag) and polls every 50ms on
// Windows; mygo has neither forwarding nor a per-region hit test, so the
// panel polls, at a frame's pace so entering the card turns hover on as
// promptly as forwarding would. Leaving the card needs no poll: the window
// takes the pointer then and sees it leave (qwNtFrame's Hovered).
const szNtPollInterval = 16 * time.Millisecond

// The Alma icon's squircle inside its 512px canvas (the rest is its own
// soft edge shadow): 50..462, with macOS's ~22.5% corner.
const (
	szNtIconSize   = 32.5 // size-10
	szNtIconInset  = szNtIconSize * 50 / 512
	szNtIconShape  = szNtIconSize * 412 / 512
	szNtIconRadius = szNtIconShape * 0.225
)

// szNtIcon is NotificationIcon: the app icon with
// drop-shadow-[0_1px_2px_rgba(0,0,0,0.18)]. A drop-shadow follows the
// image's alpha; the icon's alpha is its squircle, so a rounded box under
// it at that shape casts the same shadow.
func szNtIcon(c *ui.Context) {
	ui.Box(c).Size(szNtIconSize, szNtIconSize).Shrink(0).Children(func() {
		ui.Box(c).Absolute().Left(szNtIconInset).Top(szNtIconInset).Size(szNtIconShape, szNtIconShape).
			Radius(szNtIconRadius).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.18)).PassThrough()
		ui.Image(c, theme.AlmaIcon()).Size(szNtIconSize, szNtIconSize).Absolute().Left(0).Top(0)
	})
}

// szNtMailNotify is notifyNewMail's `account.notify` gate: the batch is
// announced only for an account that asks for it. Blocks (a timer's
// goroutine calls it); an unreadable account list lets the notice through.
func szNtMailNotify(cl *api.Client, accountID string) bool {
	if cl == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	accts, err := cl.CHEmailAccounts(ctx)
	if err != nil {
		return true
	}
	for _, ac := range accts {
		if ac.ID == accountID {
			return ac.Notify
		}
	}
	return false
}
