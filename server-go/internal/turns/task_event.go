package turns

// go-bridge(task-event): a Go-run Task subagent's progress events (added,
// delta, step, stream_error, its tool log lines) were one
// /__alma_go/turn/task-run "event" call each — about 70% of the run's
// calls — though nothing in the answer is read. Node now takes them pushed
// on the bridge socket (op task_event), handled in socket order like Go's
// broadcasts, and says so in run-setup's answer (eventPush). The call that
// pushed them did one more thing, reset the bridged turn's idle timer;
// the pushed frame does that too.
//
// The run's other ops (record, call, finish) are answered, and Node must
// have handled every event before them (the final message the finish
// completes is the last "added"); the first such op after a push fences
// the socket first.
//
// A push that fails sends it and the run's later events as calls.
// Kill switch: ALMA_NODE_TASK_EVENT=1 sends every event as a call.

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"time"
)

// TaskEventPusher sends a run's progress events on the bridge socket
// (*threads.Service).
type TaskEventPusher interface {
	PushTaskEvent(ctx context.Context, taskID, turnID string, event json.RawMessage) error
	Fence(ctx context.Context) error
}

func taskEventPushInGo() bool { return os.Getenv("ALMA_NODE_TASK_EVENT") != "1" }

const taskEventTimeout = 10 * time.Second

// taskEventPusher is the run's pusher, or nil when its events are calls.
func (t *turn) taskEventPusher(eventPush bool) TaskEventPusher {
	if !eventPush || !taskEventPushInGo() || t.r.Threads == nil {
		return nil
	}
	p, _ := t.r.Threads.(TaskEventPusher)
	return p
}

// pushEvent pushes one progress event; false sends it as the call.
func (r *taskRun) pushEvent(raw json.RawMessage) bool {
	if r.push == nil || r.pushOff.Load() {
		return false
	}
	ctx, cancel := context.WithTimeout(r.base, taskEventTimeout)
	defer cancel()
	// Marked before the send: an op racing this push fences it.
	r.unfenced.Store(true)
	if err := r.push.PushTaskEvent(ctx, r.taskID, r.turnID, raw); err != nil {
		// The rest of the run's events go as calls.
		if !r.pushOff.Swap(true) {
			log.Printf("[task-event] subagent %s: push failed (%v); its events go as calls", r.taskID, err)
		}
		return false
	}
	r.pushLogged.Do(func() { log.Printf("[task-event] subagent %s: progress events pushed to Node", r.taskID) })
	return true
}

// fenceEvents has Node handle the pushed events before an answered op.
func (r *taskRun) fenceEvents() {
	if r.push == nil || !r.unfenced.Swap(false) {
		return
	}
	ctx, cancel := context.WithTimeout(r.base, taskEventTimeout)
	defer cancel()
	if err := r.push.Fence(ctx); err != nil {
		log.Printf("[task-event] subagent %s: fence: %v", r.taskID, err)
	}
}
