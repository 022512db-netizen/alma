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

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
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
	if eventPush && t.nodeLess() {
		return localTaskSide{t} // G32e: no Node to push to
	}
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

// nodeLessRun: the run's events go to Go's own side (localTaskSide, G32).
func (r *taskRun) nodeLessRun() bool {
	_, local := r.push.(localTaskSide)
	return local
}

// pushBashPart pushes Go's own subagent gate's part update (G32d) to a
// Node-less run's card; false for a run Node holds (its gate is Node's).
func (r *taskRun) pushBashPart(req nodebridge.TurnBashRequest) bool {
	r.noteActivity()
	if !r.nodeLessRun() {
		return false
	}
	ev := jsjson.Obj("type", "bash_part", "toolCallId", req.ToolCallID, "updates", req.Updates)
	if req.Stderr != "" {
		ev.Set("stderr", req.Stderr)
	}
	raw, err := jsjson.Marshal(ev)
	if err != nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pushEvent(raw)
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

// pushBashStream (G3c): one chunk of a native Bash's output stream, pushed
// as a "bash_stream" event in place of the call:bash op=stream (whose
// answer is empty); Node feeds it to the run's bash streaming context.
// false sends the call (the push is off, or Node did not ask for it).
func (r *taskRun) pushBashStream(req nodebridge.TurnBashRequest) bool {
	r.noteActivity()
	if !r.bashPush {
		return false
	}
	ev := jsjson.Obj("type", "bash_stream", "toolCallId", req.ToolCallID)
	if req.Stdout != "" {
		ev.Set("stdout", req.Stdout)
	}
	if req.Stderr != "" {
		ev.Set("stderr", req.Stderr)
	}
	raw, err := jsjson.Marshal(ev)
	if err != nil {
		return false
	}
	// In order with the run's other events.
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pushEvent(raw)
}
