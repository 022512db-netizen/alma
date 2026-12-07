package app

// Previous Turn and Next Turn (⌘⌥↑ and ⌘⌥↓, or as rebound in Settings →
// Keyboard) in an agent's chat go to the previous and the next message
// you sent, putting it at the top of the view, as T3Code's turn
// navigation; past the last one, ⌘⌥↓ goes to the end.

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// hdcEaseInOut is the strong ease-in-out for a move on screen.
var hdcEaseInOut = ui.CubicBezier(.77, 0, .175, 1)

// hdcTurnSeen notes where the message id that opens a turn was on screen
// in the last frame, from its group's element.
func hdcTurnSeen(ps *hdcPaneSt, id string, el ui.Element) {
	b := el.Bounds()
	if b.H <= 0 {
		return
	}
	if ps.turnY == nil {
		ps.turnY = map[string]float32{}
	}
	ps.turnY[id] = b.Y
	ps.turnIDs = append(ps.turnIDs, id)
}

// hdcTurnTarget is where the view scrolls to for a step d (-1 or 1) from
// offset y, with the view's top at top on screen and the turns' tops ys
// on screen, in order; room is the space kept above the message. ok is
// false when there is nowhere to go; end, that the step is to the end.
func hdcTurnTarget(ys []float32, top, y, room float32, d int) (to float32, end, ok bool) {
	to, _, end, ok = hdcTurnTargetIdx(ys, top, y, room, d)
	return to, end, ok
}

func hdcTurnTargetIdx(ys []float32, top, y, room float32, d int) (to float32, idx int, end, ok bool) {
	const slack = 4
	if d < 0 {
		for i := len(ys) - 1; i >= 0; i-- {
			if t := y + ys[i] - top - room; t < y-slack {
				return max(0, t), i, false, true
			}
		}
		if y > slack {
			return 0, -1, false, true
		}
		return 0, -1, false, false
	}
	for i, v := range ys {
		if t := y + v - top - room; t > y+slack {
			return t, i, false, true
		}
	}
	return 0, -1, true, true
}

// hdcTurnKeys takes ⌘⌥↑ / ⌘⌥↓ for the chat, with the turns seen in the
// last frame; it starts this frame's list.
func (a *App) hdcTurnKeys(c *ui.Context, ps *hdcPaneSt) {
	ids := append([]string(nil), ps.turnIDs...)
	ys := make([]float32, 0, len(ids))
	for _, id := range ids {
		ys = append(ys, ps.turnY[id])
	}
	ps.turnIDs = ps.turnIDs[:0]
	clear(ps.turnY)
	d := 0
	switch {
	case a.pal.open:
	case a.palKey(c, "previousTurn"): // ⌘⌥↑ unless rebound (settings_keybindings.go)
		d = -1
	case a.palKey(c, "nextTurn"):
		d = 1
	}
	if d == 0 {
		return
	}
	sc := &ps.scroll
	to, idx, end, ok := hdcTurnTargetIdx(ys, sc.Bounds(c).Y, min(sc.Y, sc.MaxY), 13+a.hdcFindRoom(ps), d)
	if !ok {
		return
	}
	anim := ui.Animation{Duration: 240 * time.Millisecond, Ease: hdcEaseInOut}
	if end {
		ps.following, ps.wheelLeft = true, false
		sc.ScrollTo(0, math.MaxFloat32, anim)
		return
	}
	ps.following = false
	if idx >= 0 && idx < len(ids) {
		ps.jumpFlashID, ps.jumpFlashAt = ids[idx], time.Now()
	}
	sc.ScrollTo(0, to, anim)
}
