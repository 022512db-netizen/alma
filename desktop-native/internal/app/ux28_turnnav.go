package app

// T3Code's timeline minimap has previous/next buttons at the rail's ends:
// a long conversation is walked turn by turn. Alma's rail
// (chatview_list.go) previews and jumps on click; ⌘⌥↑ and ⌘⌥↓
// (previousTurn / nextTurn, also in the palette) step from prompt to
// prompt without reaching for it.
//
//   - ↑ goes to the start of the turn being read when its prompt has
//     scrolled out of view, else to the turn before;
//   - ↓ goes to the next prompt, and past the last to the end of the
//     thread, where the list follows the reply again;
//   - a press while a jump is still gliding steps on from its target, so
//     holding the key walks the thread.

// ux28StepTurn steps the open thread's list by d turns (-1 or 1).
func (a *App) ux28StepTurn(d int) {
	ts := a.states[a.current]
	if ts == nil || ts.data == nil {
		return
	}
	turns := a.cvTurns(ts)
	first, last := ts.list.Visible()
	pinned := -1 // a click reading back to a turn: step on from it
	if j := a.cv.tl.jump; j != nil && j.thread == ts.id {
		for i, id := range a.cv.tl.ids {
			if id == j.id {
				pinned = i
			}
		}
	}
	turn, end := ux28TargetTurn(turns, a.cv.tl.ofMsg, first, last, ts.list.AtEnd(), a.czJumpPinned(ts), pinned, d)
	switch {
	case end:
		a.cv.tl.jump = nil
		a.czGlideEnd()
		ts.list.ScrollToEnd()
		a.update(func() {})
	case turn >= 0:
		a.cvScrollToTurn(ts, turn) // chatview_list.go: as a click on the rail
	}
}

// ux28Target is the row ux28StepTurn scrolls to, or end when it goes to
// the bottom; -1 and false when there is nowhere to go (or the turn's
// prompt is not held). first and last are the visible rows, pinned the row
// a glide heads for (or -1).
func ux28Target(turns []cvTurn, ofMsg []int, first, last int, atEnd bool, pinned, d int) (int, bool) {
	t, end := ux28TargetTurn(turns, ofMsg, first, last, atEnd, pinned, -1, d)
	if t < 0 {
		return -1, end
	}
	return turns[t].msg, end
}

// ux28TargetTurn is ux28Target's turn: turns before the messages held
// (msg -1, chatview_list.go) are stepped onto like any other. pinnedTurn is
// the turn a read-back heads for (or -1).
func ux28TargetTurn(turns []cvTurn, ofMsg []int, first, last int, atEnd bool, pinned, pinnedTurn, d int) (int, bool) {
	n := len(turns)
	if n == 0 {
		return -1, false
	}
	cur, top := n-1, -1
	switch {
	case pinnedTurn >= 0 && pinnedTurn < n:
		cur = pinnedTurn
	case pinned >= 0 && pinned < len(ofMsg):
		cur, top = ofMsg[pinned], pinned
	case last >= first && first >= 0:
		top = first
		if !atEnd {
			// The timeline's current turn: a quarter down the view.
			if r := first + (last-first)/4; r < len(ofMsg) {
				cur = ofMsg[r]
			}
			// A prompt at the top is the turn being read, even when the
			// quarter mark falls in a short turn below it: else, with two
			// prompts in a row, ↑ "went back" to the prompt already on top
			// and stuck there (after T3Code #33036).
			if first < len(ofMsg) && ofMsg[first] < n && turns[ofMsg[first]].msg == first {
				cur = ofMsg[first]
			}
		}
	}
	cur = max(0, min(n-1, cur))
	if d < 0 {
		if top >= 0 && turns[cur].msg < top {
			return cur, false // back to this turn's prompt
		}
		if cur == 0 {
			return -1, false
		}
		return cur - 1, false
	}
	if cur+1 < n {
		return cur + 1, false
	}
	return -1, !atEnd
}

var (
	piChevronUp   = lucide(`<path d="m18 15-6-6-6 6"></path>`)
	piChevronDown = lucide(`<path d="m6 9 6 6 6-6"></path>`)
)
