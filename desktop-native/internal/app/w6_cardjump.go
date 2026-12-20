package app

// A crew/harness jump (scrollSubagentCardIntoView) lands on the Task
// card whose resume task id is the subagent's
// ([data-subagent-task-id] scrollIntoView block start), not on the top
// of the message hosting it. cvCrewJumpTick brings the message row in
// with ListState.ScrollTo; this then moves the list by where the card
// was laid out until its top sits where that row's did, polling for up
// to 1.5s as the reference does.

import (
	"time"

	"github.com/egoist/mygo/ui"
)

type w6Jump struct {
	ts       *threadState
	task     string
	deadline time.Time
	frame    int     // chatList frames since the jump started
	moved    int     // the frame of the last ScrollBy
	cardY    float32 // the card's top, laid out before frame cardAt
	cardAt   int
	tries    int
}

var w6Jumps = map[*App]*w6Jump{}

// w6CardJumpStart starts landing ts's list on task's card.
func (a *App) w6CardJumpStart(ts *threadState, task string) {
	if ts == nil || task == "" {
		return
	}
	w6Jumps[a] = &w6Jump{ts: ts, task: task, deadline: time.Now().Add(1500 * time.Millisecond), moved: 0, cardAt: -1}
}

// w6TaskCardSeen records where task's card was laid out: tkTaskBlock
// calls it as it builds the card.
func (a *App) w6TaskCardSeen(task string, card ui.Element) {
	j := w6Jumps[a]
	if j == nil || task != j.task {
		return
	}
	if b := card.Bounds(); b.H > 0 {
		j.cardY, j.cardAt = b.Y, j.frame
	}
}

// w6CardJumpList moves ts's list toward the card, before it is built
// with top padding pad.
func (a *App) w6CardJumpList(c *ui.Context, ts *threadState, list ui.Element, pad float32) {
	j := w6Jumps[a]
	if j == nil {
		return
	}
	if j.ts != ts || time.Now().After(j.deadline) || a.current != ts.id {
		delete(w6Jumps, a)
		return
	}
	if a.crew.jump != nil {
		// cvCrewJumpTick has not brought the row in yet.
		c.AnimationFrame()
		return
	}
	j.frame++
	// A card built in frame f was laid out with frame f-1's offset: it
	// shows the last move only once f > moved.
	if j.cardAt > j.moved {
		lb := list.Bounds()
		if lb.H > 0 {
			delta := j.cardY - (lb.Y + pad)
			if delta < 1 && delta > -1 {
				delete(w6Jumps, a)
				return
			}
			if j.tries++; j.tries > 8 {
				delete(w6Jumps, a)
				return
			}
			ts.list.ScrollBy(float64(delta))
			j.moved = j.frame
		}
	}
	c.AnimationFrame() // the next frame's layout shows where the card went
}
