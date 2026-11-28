// Package userwait keeps, by thread, the time a turn spends waiting on the
// person at the screen (a tool approval card, an AskUserQuestion). The
// turn's clocks (the per-tool timeout, the inactivity watchdog, the 4 h
// cap) run on active time only, so a card left open while the user is
// away does not fail the task (AfterActive).
package userwait

import (
	"sync"
	"time"
)

// Tracker is the waits by thread; the zero value is ready.
type Tracker struct {
	mu  sync.Mutex
	by  map[string]*thread
	now func() time.Time
}

type thread struct {
	open  int
	since time.Time     // when open went from 0 to 1
	total time.Duration // closed waits
}

func (t *Tracker) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

// Begin marks a wait in threadID; the return ends it (once). An empty
// thread is not tracked.
func (t *Tracker) Begin(threadID string) func() {
	if t == nil || threadID == "" {
		return func() {}
	}
	t.mu.Lock()
	if t.by == nil {
		t.by = map[string]*thread{}
	}
	th := t.by[threadID]
	if th == nil {
		th = &thread{}
		t.by[threadID] = th
	}
	if th.open == 0 {
		th.since = t.clock()
	}
	th.open++
	t.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			th.open--
			if th.open == 0 {
				th.total += t.clock().Sub(th.since)
			}
		})
	}
}

// State is whether threadID waits now, and the time it has waited in all
// (the open wait so far included).
func (t *Tracker) State(threadID string) (waiting bool, total time.Duration) {
	if t == nil || threadID == "" {
		return false, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	th := t.by[threadID]
	if th == nil {
		return false, 0
	}
	total = th.total
	if th.open > 0 {
		total += t.clock().Sub(th.since)
	}
	return th.open > 0, total
}

// StateFunc is a thread's wait state, as AfterActive reads it.
type StateFunc func() (waiting bool, total time.Duration)

// Merge is the state of several sources: waiting when any waits, the
// totals added (the sources never wait at once for long in one thread,
// and an overlap only gives the turn more time).
func Merge(fs ...StateFunc) StateFunc {
	return func() (bool, time.Duration) {
		var w bool
		var sum time.Duration
		for _, f := range fs {
			if f == nil {
				continue
			}
			a, b := f()
			w = w || a
			sum += b
		}
		return w, sum
	}
}

// idleRecheck is how often a clock that came due while the user is being
// waited on looks again (its own length when that is shorter).
var idleRecheck = 30 * time.Second

// AfterActive runs fn once d of active time has passed: time.AfterFunc on
// a clock that stops while state reports a wait. stop cancels it (true
// when fn had not run). A nil state is a plain timer.
func AfterActive(d time.Duration, state StateFunc, fn func()) (stop func() bool) {
	if state == nil {
		t := time.AfterFunc(d, fn)
		return t.Stop
	}
	start := time.Now()
	_, base := state()
	recheck := min(idleRecheck, d)
	var (
		mu      sync.Mutex
		timer   *time.Timer
		stopped bool
	)
	var tick func()
	tick = func() {
		waiting, total := state()
		remaining := d - (time.Since(start) - (total - base))
		mu.Lock()
		if stopped {
			mu.Unlock()
			return
		}
		if !waiting && remaining <= 0 {
			stopped = true
			mu.Unlock()
			fn()
			return
		}
		if waiting && remaining < recheck {
			remaining = recheck
		}
		timer = time.AfterFunc(remaining, tick)
		mu.Unlock()
	}
	mu.Lock()
	timer = time.AfterFunc(d, tick)
	mu.Unlock()
	return func() bool {
		mu.Lock()
		defer mu.Unlock()
		if stopped {
			return false
		}
		stopped = true
		timer.Stop()
		return true
	}
}
