package app

// bp_sleep.go: a browser tab off screen lets its page go. Each tab's web
// view is a WebContent process of its own (hundreds of MB, GBs for a heavy
// page), and every tab kept it from its first load until it was closed, in
// every chat it was opened in. After days of use seven pages nobody could
// see held 5 GB and macOS ran out of application memory
// (X: @PZzJMtKm1y73207).
//
// Now a tab not on screen keeps its page only while it is one of the
// bpMaxHiddenViews most recently seen, and for bpHiddenTTL at most. Then
// its view goes and its URL and title stay; showing the tab again loads
// that URL anew (bp_view.go bpBrowserTab), as a browser's discarded tab
// does. Kept whatever their age: the tab on screen, a page playing sound,
// a PiP mirror's tab, a tab a phone watches (k3_iablive.go) and the
// agent's parked page, which c4_agentcap.go caps and lets go once the
// agent leaves it alone for bpHiddenTTL.

import (
	"sort"
	"time"
)

const (
	bpMaxHiddenViews = 3
	bpHiddenTTL      = 20 * time.Minute
	bpSleepEvery     = 5 * time.Second
)

type bpSleepState struct {
	next  time.Time   // the next sweep, at the soonest
	wake  time.Time   // the timer's deadline
	timer *time.Timer // a frame for the next deadline, when nothing draws
}

// bpSleepTick runs from bpOverlays, after the panel drew this frame.
func (a *App) bpSleepTick() {
	s := a.bpS()
	now := time.Now()
	if now.Before(s.sleep.next) {
		return
	}
	s.sleep.next = now.Add(bpSleepEvery)
	keep := a.bpAwake()
	var hidden []*bpTab
	for _, w := range s.ws {
		for _, t := range w.tabs {
			if t.view == nil || keep[t] || t.id == w.agent || t.audible {
				continue
			}
			hidden = append(hidden, t)
		}
	}
	sleepers, next := bpSleepers(hidden, now)
	for _, t := range sleepers {
		a.bpDropView(t)
	}
	if due := a.c4AgentIdle(now); !due.IsZero() && (next.IsZero() || due.Before(next)) {
		next = due
	}
	a.bpSleepAt(next)
}

// bpAwake is the tabs whose page stays whatever its age.
func (a *App) bpAwake() map[*bpTab]bool {
	s := a.bpS()
	keep := map[*bpTab]bool{}
	if a.artOwner() != "" { // the thread on screen (or herdr chat): its dock's tab
		if w := s.ws[bpWsKey(a.artS().wsID)]; w != nil {
			if t := w.activeTab(); t != nil {
				keep[t] = true
			}
		}
	}
	for _, it := range s.pip.items {
		if it.tab != nil {
			keep[it.tab] = true
		}
	}
	for _, t := range a.k3Live().watched {
		keep[t] = true
	}
	return keep
}

// bpSleepers picks the hidden tabs to let go: all but the
// bpMaxHiddenViews seen last, and those unseen for bpHiddenTTL. next is
// when the first of the rest is due (zero: none).
func bpSleepers(hidden []*bpTab, now time.Time) (out []*bpTab, next time.Time) {
	sort.SliceStable(hidden, func(i, j int) bool { return hidden[i].seenAt.After(hidden[j].seenAt) })
	for i, t := range hidden {
		due := t.seenAt.Add(bpHiddenTTL)
		if i >= bpMaxHiddenViews || !now.Before(due) {
			out = append(out, t)
			continue
		}
		if next.IsZero() || due.Before(next) {
			next = due
		}
	}
	return out, next
}

// bpSleepAt asks for a frame at t, so a window nobody touches still lets
// its hidden pages go.
func (a *App) bpSleepAt(t time.Time) {
	st := &a.bpS().sleep
	if t.IsZero() || a.win == nil || (st.timer != nil && !st.wake.After(t)) {
		return
	}
	if st.timer != nil {
		st.timer.Stop()
	}
	st.wake = t
	st.timer = time.AfterFunc(time.Until(t)+time.Second, func() {
		a.update(func() {
			st.timer, st.wake, st.next = nil, time.Time{}, time.Time{}
		})
	})
}
