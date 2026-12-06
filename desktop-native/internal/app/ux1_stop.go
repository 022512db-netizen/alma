package app

import "time"

// Stopping a turn, made click-safe (as T3 Code does, and Codex's Esc):
//   - Esc in the composer stops the turn — the slash and @ pickers take
//     their own Esc first;
//   - a Stop pressed shows "Stopping…" until the turn ends (at most
//     ux1StopPatience, after which Stop is offered again);
//   - the Send button that takes Stop's place ignores clicks for
//     ux1StopGuard, so a double-click on Stop can't send the draft.
type ux1StopState struct{ at, ended time.Time }

var (
	ux1StopPatience = 10 * time.Second
	ux1StopGuard    = 500 * time.Millisecond
	ux1NaturalGuard = 350 * time.Millisecond
	ux1Now          = time.Now
)

// ux1TurnEnded records a natural turn completion so a pointer click already
// moving toward the Stop button doesn't fire the newly-morphed Send button
// (coyote time on morphing controls; keyboard Enter is unaffected).
func (a *App) ux1TurnEnded(threadID string) {
	if threadID == "" {
		return
	}
	if a.ux1TurnEnd == nil {
		a.ux1TurnEnd = map[string]time.Time{}
	}
	a.ux1TurnEnd[threadID] = ux1Now()
	time.AfterFunc(ux1NaturalGuard+10*time.Millisecond, func() { a.update(func() {}) })
}

// ux1PointerGuard reports whether threadID's morphing Stop→Send button is
// within the post-turn-end coyote window.
func (a *App) ux1PointerGuard(threadID string) bool {
	if threadID == "" || a.generating[threadID] {
		return false
	}
	at, ok := a.ux1TurnEnd[threadID]
	if !ok {
		return false
	}
	if ux1Now().Sub(at) < ux1NaturalGuard {
		return true
	}
	delete(a.ux1TurnEnd, threadID)
	return false
}

func (a *App) ux1Stop(threadID string) {
	if threadID == "" || a.ux1Stopping(threadID) {
		return
	}
	if a.ux1Stops == nil {
		a.ux1Stops = map[string]*ux1StopState{}
	}
	a.ux1Stops[threadID] = &ux1StopState{at: ux1Now()}
	a.stop(threadID)
	time.AfterFunc(ux1StopPatience, func() { a.update(func() {}) })
}

// ux1Stopping: a Stop is in flight and the turn is still going.
func (a *App) ux1Stopping(threadID string) bool {
	st := a.ux1Stops[threadID]
	return st != nil && st.ended.IsZero() && a.generating[threadID] && ux1Now().Sub(st.at) < ux1StopPatience
}

// ux1Guard: the turn a Stop ended has just ended — Send stays inert for a
// moment. Called while building the idle composer.
func (a *App) ux1Guard(threadID string) bool {
	st := a.ux1Stops[threadID]
	if st == nil || a.generating[threadID] {
		return false
	}
	now := ux1Now()
	if st.ended.IsZero() {
		st.ended = now
		time.AfterFunc(ux1StopGuard, func() { a.update(func() {}) })
	}
	if now.Sub(st.ended) < ux1StopGuard {
		return true
	}
	delete(a.ux1Stops, threadID)
	return false
}

// ux1EscStop is the Escape chain's last link: with nothing else to close,
// Esc stops the open thread's turn (as in Codex and Claude Code).
func (a *App) ux1EscStop() bool {
	id := a.current
	if id == "" || !a.generating[id] || a.hdsOn() {
		return false
	}
	a.ux1Stop(id)
	return true
}
