package turns

// A model switched while a turn runs, then a steer sent (Discord: jym):
// the fold continued the turn on the model it started with, and the
// follow-up a late steer starts took the turn's model too, so the switch
// only showed on the turn after. Now a steer that finds the thread on
// another model is not folded: the turn ends where it is and the steer's
// follow-up turn runs on the thread's model, prepared for it from scratch
// (system prompt, tools, provider options), as a fresh send would be.

import (
	"context"
	"log"
)

// threadModelNow is chat_threads.model ("" when it cannot be read).
func (t *turn) threadModelNow() string {
	if t.r == nil || t.r.DB == nil {
		return ""
	}
	db := t.r.DB()
	if db == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), stepsTimeout)
	defer cancel()
	var m *string
	if err := db.QueryRowContext(ctx, `SELECT model FROM chat_threads WHERE id = ?`, t.p.ThreadID).Scan(&m); err != nil || m == nil {
		return ""
	}
	return *m
}

// modelSwitched answers the thread's model when it is no longer the one
// the turn started on (startModel, read as the turn began), else "".
func modelSwitched(startModel, now string) string {
	if startModel == "" || now == "" || now == startModel {
		return ""
	}
	return now
}

// steerModelSwitch is the fold's check: the model the steers should run
// on instead of this turn's, else "".
func (t *turn) steerModelSwitch() string {
	to := modelSwitched(t.startModel, t.threadModelNow())
	if to != "" {
		log.Printf("[Steering] turn %s: thread %s switched to %s mid-turn; ending the turn so the steer runs on it", t.p.TurnID, t.p.ThreadID, to)
	}
	return to
}
