package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// An agent's chat builds only a window of a long session. Every item the
// chat builds is laid out, and its Markdown parsed, in every frame; a
// session of thousands of turns took seconds a frame and most of a
// gigabyte, until the app stopped answering or was killed (X, 2026-11-17).
// The chat builds the last hdcWinKeep items while it follows the end; the
// reader going up to the top puts hdcWinPage more above, the way an older
// page from the computer comes in (hdc_layout.go), and the store's next
// page only once everything loaded is shown. Away from the end, what is
// far below the reader is let go, and comes back before they reach it;
// what is far above is let go once the view rests, the scroll moved by its
// height.
const (
	hdcWinKeep = 240
	hdcWinPage = 120
	// hdcWinWarm: items a chat shown anew builds in a frame (hdcWarm).
	hdcWinWarm = 32
)

// hdcWarm cuts the window [start, end) of a chat shown anew — another tab,
// pane or session picked — to its last items, and gives it hdcWinWarm more
// each frame until it builds the whole window. Every item is laid out the
// frame it is first built: switching to a tab of a long session laid out
// its 240 last items at once, 427 text layouts in 560ms in which the app
// froze (Discord: Sloan). The reader sees the end, so what is above comes
// in out of sight. Away from the end, find or a cite reaching an item, the
// whole window is built at once, as before.
func (a *App) hdcWarm(c *ui.Context, ps *hdcPaneSt, items []herdr.ChatItem, start, end int) int {
	f := c.Frame()
	if f == 0 {
		return start
	}
	anew := ps.builtFrame == 0 || ps.builtFrame+1 < f
	if ps.builtFrame != f {
		ps.builtFrame = f
		switch {
		case anew:
			ps.warm = hdcWinWarm
		case ps.warm > 0:
			ps.warm += hdcWinWarm
		}
	}
	following := ps.following && ps.anchor == nil && ps.oldHold == 0
	if ps.warm == 0 || !following || len(a.hdcWinTargets(ps)) > 0 || end-start <= ps.warm {
		ps.warm = 0
		return start
	}
	i := end - ps.warm
	for i > start && hdcStepHead(items[i]) && hdcStepHead(items[i-1]) {
		i--
	}
	c.Invalidate() // the next frame builds more
	return i
}

// hdcWindow is the part of items the chat builds, [start, end): the window
// slides with the end while the reader follows it, holds about the reader
// while they read, and reaches out to a match of find in chat or a cite's
// jump.
func (a *App) hdcWindow(c *ui.Context, ps *hdcPaneSt, items []herdr.ChatItem) (start, end int) {
	n := len(items)
	if n == 0 {
		ps.winFirst, ps.winTop, ps.winLast = "", false, ""
		return 0, 0
	}
	start = -1
	switch {
	case ps.winTop:
		start = 0
	case ps.winFirst != "":
		start = hdcItemIndex(items, ps.winFirst)
	}
	following := ps.following && ps.anchor == nil && ps.oldHold == 0
	if start < 0 {
		start = hdcWinCut(items, n-hdcWinKeep)
	} else if following && n-start > hdcWinKeep+hdcWinPage {
		start = hdcWinCut(items, n-hdcWinKeep)
	}
	end = n
	if following {
		ps.winLast = ""
	} else if ps.winLast != "" {
		if i := hdcItemIndex(items, ps.winLast); i > start {
			end = i
		} else {
			ps.winLast = ""
		}
	}

	targets := a.hdcWinTargets(ps)
	for _, id := range targets {
		if i := hdcItemIndex(items, id); i >= 0 {
			if i < start {
				start = hdcWinCut(items, i)
			}
			if i >= end {
				end = n
			}
		}
	}
	sc := &ps.scroll
	view := sc.Bounds(c)
	if !following && len(targets) == 0 && view.H > 0 {
		end = hdcWinTail(ps, items, start, end, view)
		start = hdcWinHead(ps, items, start, end, view)
	}
	ps.winFirst, ps.winTop = items[start].ID, start == 0
	ps.winLast = ""
	if end < n {
		ps.winLast = items[end].ID
	}
	return start, end
}

// hdcWinTail is where the window ends: what lies a couple of pages below
// the view is let go, and a page more comes back as the reader nears the
// end of what is built. Nothing on screen moves either way.
func hdcWinTail(ps *hdcPaneSt, items []herdr.ChatItem, start, end int, view ui.Rect) int {
	sc := &ps.scroll
	if end < len(items) && sc.MaxY-sc.Y < 2*view.H {
		i := min(len(items), end+hdcWinPage)
		for i < len(items) && (items[i].Kind != herdr.KindUser || items[i].Queued) {
			i++
		}
		return i
	}
	below := view.Y + 4*view.H
	for _, id := range ps.turnIDs {
		if ps.turnY[id] <= below {
			continue
		}
		if i := hdcItemIndex(items, id); i > start && end-i > 2*hdcWinPage {
			return i
		}
		break
	}
	return end
}

// hdcWinHead is where the window starts: what lies a couple of pages above
// the view is let go once the view rests, and the scroll moves up by the
// height it took, from where the turns were in the last frame.
func hdcWinHead(ps *hdcPaneSt, items []herdr.ChatItem, start, end int, view ui.Rect) int {
	sc := &ps.scroll
	if sc.Scrolling() {
		return start
	}
	first := items[start]
	y0, ok := ps.turnY[first.ID]
	if !ok || first.Kind != herdr.KindUser {
		return start
	}
	above := view.Y - 3*view.H
	cutAt, cutY := -1, float32(0)
	for _, id := range ps.turnIDs {
		y := ps.turnY[id]
		if y >= above {
			break
		}
		if i := hdcItemIndex(items, id); i > start && i < end {
			cutAt, cutY = i, y
		}
	}
	if cutAt < 0 || cutAt-start <= 2*hdcWinPage {
		return start
	}
	d := cutY - y0
	if !ps.olderShown {
		// "Load earlier messages" comes in above: its height and the gap.
		d -= 22.75 + 18
	}
	sc.Y = max(0, sc.Y-d)
	return cutAt
}

// hdcWinOlder puts the next page of what is loaded above the window, as
// the reader reached the top; false when the window starts at the first
// item loaded.
func hdcWinOlder(ps *hdcPaneSt, items []herdr.ChatItem) bool {
	start := hdcItemIndex(items, ps.winFirst)
	if ps.winTop || start <= 0 {
		return false
	}
	start = hdcWinCut(items, start-hdcWinPage)
	ps.winFirst, ps.winTop = items[start].ID, start == 0
	return true
}

// hdcWinTargets are the items the chat has to build: find's current match
// and a cite's source.
func (a *App) hdcWinTargets(ps *hdcPaneSt) []string {
	var out []string
	if f := &a.find; f.open && f.thread == hdcFindKey(ps) && f.idx >= 0 && f.idx < len(f.hits) {
		out = append(out, f.hits[f.idx].id)
	}
	if ps.citeFlash != nil {
		out = append(out, ps.citeFlash.id)
	}
	if ps.tl.jump != "" {
		out = append(out, ps.tl.jump) // hdc_timeline.go: a turn the rail goes to
	}
	return out
}

// hdcWinCut moves a start at i back to where a turn begins, so the chat
// does not open in the middle of one, or, when that turn is long, to the
// start of the run of steps it falls in.
func hdcWinCut(items []herdr.ChatItem, i int) int {
	i = max(0, min(i, len(items)-1))
	for j := i; j >= 0 && i-j <= hdcWinPage; j-- {
		if items[j].Kind == herdr.KindUser {
			return j
		}
	}
	for i > 0 && hdcStepHead(items[i]) && hdcStepHead(items[i-1]) {
		i--
	}
	return i
}
