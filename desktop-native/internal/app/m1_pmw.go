package app

// The macOS More popup's motion and placement (m1), as Electron's
// moreMenuWin and MoreMenuWindow.tsx play them:
//
//   - MoreMenuWindow's `visible` turns true at the first more-menu:set-anchor
//     and nothing turns it false again (main.ts never sends more-menu:hide),
//     so only the first open plays the 150ms ease-out fade and 4px
//     (3.25 DIP) rise; later opens show the bubble at once;
//   - hideMoreMenu is moreMenuWin.hide(): the popup goes at once, no fade
//     out;
//   - placeMoreMenu clamps the window's top to the work area's top + 4
//     (y = max(workArea.y + 4, y)) where mygo's flyout would flip below
//     the button.

import (
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var (
	m1PmwMu    sync.Mutex
	m1PmwFirst = map[*pmwState]time.Time{} // when the popup first opened
)

// m1PmwFade is the bubble's fade-in progress at this build of the popup:
// 0 → 1 over the first open, 1 on every later one.
func m1PmwFade(c *ui.Context, s *pmwState, open bool) float32 {
	if !open {
		return 1
	}
	now := c.Now()
	m1PmwMu.Lock()
	at, ok := m1PmwFirst[s]
	if !ok {
		at = now
		m1PmwFirst[s] = now
	}
	m1PmwMu.Unlock()
	el := now.Sub(at)
	if el >= radixDuration {
		return 1
	}
	c.AnimationFrame()
	return twEaseOut(float32(el) / float32(radixDuration))
}

// m1PmwClampY is placeMoreMenu's y clamp on r (the owner's content DIPs,
// the owner's content at cb): its top no higher than 4 below the top of
// the work area of the display the button trig is on.
func m1PmwClampY(r mygo.Rectangle, cb mygo.Rectangle, trig ui.Rect) mygo.Rectangle {
	d := mygo.Screen.DisplayMatching(mygo.Rectangle{
		X: cb.X + int(trig.X), Y: cb.Y + int(trig.Y), Width: max(int(trig.W), 1), Height: max(int(trig.H), 1),
	})
	if d.WorkArea.Width == 0 {
		return r
	}
	if top := d.WorkArea.Y + 4 - cb.Y; r.Y < top {
		r.Y = top
	}
	return r
}
