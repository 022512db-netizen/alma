package app

// The conversation timeline in an agent's chat: Alma's chat's rail
// (chatview_list.go, cvTlRail), one marker per turn, the turn in view
// darker, the preview card on hover, a click to go there. The turns are
// the session's: each message you sent opens one, the agent's replies are
// its body. The chat builds only a window of a long session
// (hdc_window.go), so where each turn is comes from the turns built in the
// last frame (hdc_turnjump.go, hdcTurnSeen), and a click on one outside
// the window has the window reach out to it first, as a cite's jump does.

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type hdcTlSt struct {
	n       int
	lastID  string
	lastLen int
	turns   []cvTurn
	ids     []string       // turn -> the item that opens it
	of      map[string]int // that item -> its turn
	// jump is the item a click goes to until it is built and the view
	// moves there; pin, 1 + the turn shown current while it glides.
	jump    string
	tries   int
	pin     int
	glided  bool
	leading bool       // turn 0 is what came before the first message sent
	cur     int        // the turn shown current in the last frame
	shown   bool       // the rail was drawn in the last frame
	band    [2]float32 // the band it was given, on screen
}

// hdcTlStarts is whether it opens a turn: a message you sent.
func hdcTlStarts(it *herdr.ChatItem) bool { return it.Kind == herdr.KindUser && !it.Queued }

// hdcTlTurns groups the session into turns, recomputed only when it
// changes (a new item, the last one growing).
func hdcTlTurns(ps *hdcPaneSt, all []herdr.ChatItem) []cvTurn {
	t := &ps.tl
	lastID, lastLen := "", 0
	if n := len(all); n > 0 {
		lastID, lastLen = all[n-1].ID, len(all[n-1].Text)
	}
	if t.turns != nil && t.n == len(all) && t.lastID == lastID && t.lastLen == lastLen {
		return t.turns
	}
	t.n, t.lastID, t.lastLen = len(all), lastID, lastLen
	t.turns, t.ids, t.leading = t.turns[:0], t.ids[:0], false
	if t.of == nil {
		t.of = map[string]int{}
	}
	clear(t.of)
	cur := -1
	for i := range all {
		it := &all[i]
		if it.Kind != herdr.KindUser && it.Kind != herdr.KindAssistant || it.Queued {
			continue
		}
		text := strings.TrimSpace(it.Text)
		if hdcTlStarts(it) || cur < 0 {
			tn := cvTurn{msg: i, length: len(text)}
			if it.Kind == herdr.KindUser {
				tn.title = text
			} else {
				tn.body = text
				t.leading = true
			}
			t.turns = append(t.turns, tn)
			t.ids = append(t.ids, it.ID)
			cur = len(t.turns) - 1
			t.of[it.ID] = cur
			continue
		}
		tn := &t.turns[cur]
		if tn.body == "" {
			tn.body = text
		} else if text != "" {
			tn.body += " " + text
		}
		tn.length += len(text)
	}
	minL, maxL := 0, 1
	for i, tn := range t.turns {
		if i == 0 || tn.length < minL {
			minL = tn.length
		}
		maxL = max(maxL, tn.length)
	}
	for i := range t.turns {
		tn := &t.turns[i]
		rgTlCardText(tn) // rg_timeline.go: toPreview, capped
		if maxL == minL {
			tn.width = (cvTlMinW + cvTlMaxW) / 2
			continue
		}
		r := float32(tn.length-minL) / float32(maxL-minL)
		tn.width = float32(int((cvTlMinW+r*(cvTlMaxW-cvTlMinW))*4+0.5)) / 4
	}
	return t.turns
}

// hdcTlShown is Chat.tsx's rule: the rail past five messages.
func hdcTlShown(all []herdr.ChatItem) bool {
	n := 0
	for i := range all {
		if k := all[i].Kind; (k == herdr.KindUser || k == herdr.KindAssistant) && !all[i].Queued {
			if n++; n > cvTlMinMsgs {
				return true
			}
		}
	}
	return false
}

// hdcTlCurrent is the turn in view: the last at the end, the first at the
// top, else the one a quarter of the way down the view.
func hdcTlCurrent(ps *hdcPaneSt, view ui.Rect, n int) int {
	t := &ps.tl
	if t.pin > 0 && t.pin <= n {
		return t.pin - 1
	}
	if ps.atBottom || len(ps.turnIDs) == 0 {
		return n - 1
	}
	sc := &ps.scroll
	if ps.winTop && sc.Y <= 4 {
		return 0
	}
	line := view.Y + view.H/4
	cur := -1
	for _, id := range ps.turnIDs {
		if ps.turnY[id] > line {
			break
		}
		if i, ok := t.of[id]; ok {
			cur = i
		}
	}
	if cur < 0 {
		// Above the first turn built: that one, or what came before it.
		if i, ok := t.of[ps.turnIDs[0]]; ok {
			cur = i
			if i > 0 && ps.winTop {
				cur = i - 1
			}
		} else {
			cur = n - 1
		}
	}
	return max(0, min(n-1, cur))
}

// hdcTlGo starts the move to turn i: its message at the top of the view.
func (a *App) hdcTlGo(ps *hdcPaneSt, i int) {
	t := &ps.tl
	if i < 0 || i >= len(t.ids) {
		return
	}
	t.jump, t.tries, t.pin, t.glided = t.ids[i], 0, i+1, false
	if i == 0 && t.leading {
		ps.winTop = true // nothing marks where it starts: the top
	}
	ps.following = false
	a.update(func() {})
}

// hdcTlTick moves the view once the clicked turn is built, and lets the
// pin go when the move ends.
func (a *App) hdcTlTick(c *ui.Context, ps *hdcPaneSt) {
	t := &ps.tl
	sc := &ps.scroll
	if t.jump != "" {
		y, ok := ps.turnY[t.jump]
		top := t.leading && len(t.ids) > 0 && t.jump == t.ids[0]
		if !ok && !top {
			if t.tries++; t.tries > 60 {
				t.jump, t.pin = "", 0 // it left the chat
				return
			}
			c.AnimationFrame()
			return
		}
		view := sc.Bounds(c)
		to := float32(0)
		if !top {
			to = min(max(0, min(sc.Y, sc.MaxY)+y-view.Y-13-a.hdcFindRoom(ps)), sc.MaxY)
		}
		ps.following = false
		if to >= sc.MaxY-1 {
			ps.following = true
			sc.ScrollTo(0, math.MaxFloat32, ui.Animation{Duration: 240 * time.Millisecond, Ease: hdcEaseInOut})
		} else {
			sc.ScrollTo(0, to, ui.Animation{Duration: 240 * time.Millisecond, Ease: hdcEaseInOut})
		}
		t.jump, t.glided = "", true
		c.AnimationFrame()
		return
	}
	if t.pin > 0 && t.glided && !sc.Scrolling() {
		t.pin, t.glided = 0, false
	}
}

// hdcTimeline draws the rail in the chat's scroll area wrap, in the band
// from below its top to above the composer (wrap ends where the composer
// starts).
func (a *App) hdcTimeline(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, all []herdr.ChatItem, wrap ui.Element) {
	a.hdcTlTick(c, ps)
	ps.tl.shown = false
	if !hdcTlShown(all) {
		return
	}
	turns := hdcTlTurns(ps, all)
	if len(turns) == 0 {
		return
	}
	wb := wrap.Bounds()
	if wb.H <= 0 {
		c.After(0)
		return
	}
	cur := hdcTlCurrent(ps, ps.scroll.Bounds(c), len(turns))
	ps.tl.cur = cur
	ps.tl.band = [2]float32{wb.Y + 16 + a.hdcFindRoom(ps), wb.Y + wb.H - 12}
	ps.tl.shown = a.cvTlRail(c, p, cvTlSrc{
		id: "hd:" + ps.key, turns: turns, cur: cur,
		zoneStart: ps.tl.band[0], zoneEnd: ps.tl.band[1],
		scrollTo: func(i int) { a.hdcTlGo(ps, i) },
	}, wrap)
}
