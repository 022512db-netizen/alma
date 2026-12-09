package chromelive

import "math"

// scrollGrace is SCROLL_GRACE_MS: a scroll Chrome has taken without moving
// the document is shown after this long (ms).
const scrollGrace = 60

// scrollEntry is one of the viewer's scrolls (several, merged, while one
// waits its turn).
type scrollEntry struct {
	id     float64
	dy     float64
	sent   bool
	doneAt int64 // ms; 0: not done
	done   bool
}

// scrollLedger is chrome-live-scroll.ts ScrollLedger: which of a viewer's
// scrolls a frame already shows. Times are ms.
type scrollLedger struct {
	entries   []*scrollEntry
	applied   float64 // the last scroll id the page shows
	lastY     float64
	haveY     bool
	lastScale float64
}

// add is a viewer's scroll, queued (not yet sent to Chrome).
func (l *scrollLedger) add(id, dy float64) *scrollEntry {
	e := &scrollEntry{id: id, dy: dy}
	l.entries = append(l.entries, e)
	return e
}

// merge adds a scroll to one still waiting its turn: one wheel event for both.
func (l *scrollLedger) merge(e *scrollEntry, id, dy float64) {
	e.id = math.Max(e.id, id)
	e.dy += dy
}

func (l *scrollLedger) markSent(e *scrollEntry) { e.sent = true }

// markDone: Chrome has taken it (or it was given up on).
func (l *scrollLedger) markDone(e *scrollEntry, now int64) {
	e.doneAt, e.done = now, true
}

// onFrame is a frame with the page's scroll offset (CSS px) at its page
// scale, when it has them; the last scroll id it shows.
func (l *scrollLedger) onFrame(scrollY, scale *float64, now int64) float64 {
	if scrollY != nil && !math.IsNaN(*scrollY) && !math.IsInf(*scrollY, 0) && scale != nil && *scale > 0 {
		y := *scrollY * *scale
		if l.haveY && math.Abs(*scale-l.lastScale) < 1e-3 {
			moved := y - l.lastY
			sum := 0.0
			// The scrolls that add up to how far the page moved (closer with each one).
			for len(l.entries) > 0 && l.entries[0].sent {
				e := l.entries[0]
				if math.Abs(sum+e.dy-moved) >= math.Abs(sum-moved)-0.5 {
					break
				}
				sum += e.dy
				l.take()
			}
		}
		l.lastY, l.haveY = y, true
		l.lastScale = *scale
	}
	l.idle(now)
	return l.applied
}

// idle takes the scrolls Chrome has had for a while without the document
// moving; true when that changed what the page shows.
func (l *scrollLedger) idle(now int64) bool {
	changed := false
	for len(l.entries) > 0 {
		e := l.entries[0]
		if !e.done || now-e.doneAt < scrollGrace {
			break
		}
		l.take()
		changed = true
	}
	return changed
}

// nextIdleAt is when the oldest scroll waiting to be shown is taken by
// idle (ok false: none is done yet).
func (l *scrollLedger) nextIdleAt() (int64, bool) {
	if len(l.entries) == 0 || !l.entries[0].done {
		return 0, false
	}
	return l.entries[0].doneAt + scrollGrace, true
}

// reset: another tab, or another page size; whatever was waiting is let go.
func (l *scrollLedger) reset() {
	for len(l.entries) > 0 {
		l.take()
	}
	l.haveY = false
	l.lastY = 0
	l.lastScale = 0
}

func (l *scrollLedger) take() {
	e := l.entries[0]
	l.entries = l.entries[1:]
	l.applied = math.Max(l.applied, e.id)
}
