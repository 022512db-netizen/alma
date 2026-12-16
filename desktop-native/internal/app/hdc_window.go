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
	// hdcWinStepCap: maximum window-budget weight of one contiguous run of
	// step items (thinking/tool calls). A collapsed tool-heavy turn renders
	// as a single summary line, so counting raw items 1:1 dropped every
	// earlier turn above a 250-step turn and left the pane half-empty.
	hdcWinStepCap = 3
	// Raw-item safety ceilings keep pathological thousands-of-steps runs bounded.
	hdcWinMaxRawKeep = 2400
	hdcWinMaxRawPage = 1200
)

// hdcWinUnits is the window-budget weight of items: messages count as 1, and
// each contiguous run of step items (thinking/tools) counts as at most
// hdcWinStepCap.
func hdcWinUnits(items []herdr.ChatItem) int {
	units, run := 0, 0
	for i := range items {
		if hdcStepHead(items[i]) {
			if run < hdcWinStepCap {
				run++
				units++
			}
			continue
		}
		run = 0
		units++
	}
	return units
}

// hdcWinBack walks backward from end (exclusive) up to budget units (and at
// most maxRaw raw items when maxRaw > 0) and returns the start index in
// [minStart, end).
func hdcWinBack(items []herdr.ChatItem, minStart, end, budget, maxRaw int) int {
	if end <= minStart {
		return minStart
	}
	units, raw, run := 0, 0, 0
	i := end
	for i > minStart {
		next := i - 1
		step := hdcStepHead(items[next])
		add := 1
		if step && run >= hdcWinStepCap {
			add = 0
		}
		if i < end && (units+add > budget || (maxRaw > 0 && raw+1 > maxRaw)) {
			break
		}
		i = next
		raw++
		if step {
			if run < hdcWinStepCap {
				run++
				units++
			}
		} else {
			run = 0
			units++
		}
	}
	return i
}

// hdcWinForward walks forward from start up to budget units (and at most
// maxRaw raw items when maxRaw > 0) and returns the exclusive end index in
// (start, len(items)].
func hdcWinForward(items []herdr.ChatItem, start, budget, maxRaw int) int {
	n := len(items)
	if start >= n {
		return n
	}
	units, raw, run := 0, 0, 0
	i := start
	for i < n {
		step := hdcStepHead(items[i])
		add := 1
		if step && run >= hdcWinStepCap {
			add = 0
		}
		if i > start && (units+add > budget || (maxRaw > 0 && raw+1 > maxRaw)) {
			break
		}
		i++
		raw++
		if step {
			if run < hdcWinStepCap {
				run++
				units++
			}
		} else {
			run = 0
			units++
		}
	}
	return i
}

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
	following := ps.following && ps.anchor == nil && ps.oldHold == 0 && !ps.olderKeep
	if ps.warm == 0 || !following || len(a.hdcWinTargets(ps)) > 0 || hdcWinUnits(items[start:end]) <= ps.warm {
		ps.warm = 0
		return start
	}
	i := hdcWinBack(items, start, end, ps.warm, 0)
	for i > start && hdcStepHead(items[i]) && hdcStepHead(items[i-1]) {
		i--
	}
	if i > start && items[i-1].Kind == herdr.KindUser {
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
		ps.olderKeep, ps.olderKeepID = false, ""
		return 0, 0
	}
	start = -1
	switch {
	case ps.winTop:
		start = 0
	case ps.winFirst != "":
		start = hdcItemIndex(items, ps.winFirst)
	}
	sc := &ps.scroll
	view := sc.Bounds(c)
	f := c.Frame()
	anchoring := ps.anchor != nil || ps.oldHold > 0 || (f > 0 && ps.olderShiftFrame == f)
	if !anchoring && ps.olderKeep {
		if !ps.following {
			ps.olderKeep, ps.olderKeepID = false, ""
		} else if idx := hdcItemIndex(items, ps.olderKeepID); idx >= 0 && hdcWinUnits(items[idx+1:]) > hdcWinKeep {
			ps.olderKeep, ps.olderKeepID = false, ""
		}
	}
	following := ps.following && !anchoring
	if start < 0 {
		start = hdcWinCut(items, hdcWinBack(items, 0, n, hdcWinKeep, hdcWinMaxRawKeep))
	} else if following && !ps.olderKeep && (hdcWinUnits(items[start:n]) > hdcWinKeep+hdcWinPage || n-start > hdcWinMaxRawKeep+hdcWinMaxRawPage) {
		cut := hdcWinCut(items, hdcWinBack(items, 0, n, hdcWinKeep, hdcWinMaxRawKeep))
		// Never evict items currently visible or right above the viewport
		// (e.g. a short collapsed tail whose older page sits on screen).
		if cut > start && hdcWinSafeEvict(ps, items, start, cut, view) {
			start = cut
		}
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
	if !following && !anchoring && len(targets) == 0 && view.H > 0 {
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
		i := hdcWinForward(items, end, hdcWinPage, hdcWinMaxRawPage)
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
		if i := hdcItemIndex(items, id); i > start && (hdcWinUnits(items[i:end]) > 2*hdcWinPage || end-i > 2*hdcWinMaxRawPage) {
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
	if cutAt < 0 || (hdcWinUnits(items[start:cutAt]) <= 2*hdcWinPage && cutAt-start <= 2*hdcWinMaxRawPage) {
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
	next := hdcWinCut(items, hdcWinBack(items, 0, start, hdcWinPage, hdcWinMaxRawPage))
	if next >= start {
		next = start - 1
	}
	ps.winFirst, ps.winTop = items[next].ID, next == 0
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

// hdcWinSafeEvict reports whether evicting items[:cut] while following the end
// will only drop content safely above the viewport (at least one viewport up),
// never ripping visible older messages off screen.
func hdcWinSafeEvict(ps *hdcPaneSt, items []herdr.ChatItem, start, cut int, view ui.Rect) bool {
	if view.H <= 0 {
		return true
	}
	above := view.Y - view.H
	if y, ok := ps.turnY[items[cut].ID]; ok {
		return y < above
	}
	// If the user turn opening cut's turn is already laid out on or near the
	// screen, cut itself (which lies below it) cannot be safely above view.
	for j := cut - 1; j >= start; j-- {
		if items[j].Kind == herdr.KindUser {
			if y, ok := ps.turnY[items[j].ID]; ok && y >= above {
				return false
			}
			break
		}
	}
	// If another user turn exists after cut, use its laid-out position when
	// known; if it is brand new (burst growth), evicting up to cut is safe.
	for j := cut + 1; j < len(items); j++ {
		if items[j].Kind == herdr.KindUser {
			if y, ok := ps.turnY[items[j].ID]; ok {
				return y < above
			}
			return true
		}
	}
	return ps.scroll.MaxY > 2*view.H
}

// hdcWinCut moves a start at i back to where a turn begins, so the chat
// does not open in the middle of one, or, when that turn is long, to the
// start of the run of steps it falls in (and the user prompt opening it).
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
	if i > 0 && items[i-1].Kind == herdr.KindUser {
		i--
	}
	return i
}

