package turns

// G3c: a Go-driven run's record (go-task-run.ts goTaskRunOp's record op) is
// written on Go's copy of the task map (internal/tasks, which writes
// tasks.json when Go stores the records) and answered from it; the same
// write goes to Node as a pushed "record" task event, whose handling
// (adoptTaskFields on Node's map, startRun, the crew sync, the completion
// listeners, endRun) is the op's. A copy that cannot take the write, or a
// push that fails, leaves it to the op.

import (
	"log"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/tasks"
)

func taskFieldsOf(fs []nodebridge.TurnTaskField) []tasks.Field {
	out := make([]tasks.Field, len(fs))
	for i, f := range fs {
		out[i] = tasks.Field{K: f.K, V: f.V}
	}
	return out
}

func taskFieldsJS(fs []nodebridge.TurnTaskField) ([]any, bool) {
	out := make([]any, 0, len(fs))
	for _, f := range fs {
		o := jsjson.Obj("k", f.K)
		if len(f.V) > 0 {
			v, err := jsjson.Decode(f.V)
			if err != nil {
				return nil, false
			}
			o.Set("v", v)
		}
		out = append(out, o)
	}
	return out, true
}

// recordEvent is the record op's body as a task event.
func recordEvent(req nodebridge.TurnTaskRunRequest) ([]byte, bool) {
	ev := jsjson.Obj("type", "record")
	if req.Start {
		ev.Set("start", true)
	}
	if len(req.Base) > 0 {
		base, ok := taskFieldsJS(req.Base)
		if !ok {
			return nil, false
		}
		ev.Set("base", base)
	}
	fields, ok := taskFieldsJS(req.Fields)
	if !ok {
		return nil, false
	}
	ev.Set("fields", fields)
	if req.Background {
		ev.Set("background", true)
	}
	if req.GoFinish {
		ev.Set("goFinish", true)
	}
	if len(req.Result) > 0 {
		res, err := jsjson.Decode(req.Result)
		if err != nil {
			return nil, false
		}
		ev.Set("result", res)
		if req.CrewResult {
			ev.Set("crewResult", true)
		}
	}
	raw, err := jsjson.Marshal(ev)
	return raw, err == nil
}

// recordInGo writes the record on Go's copy and pushes it to Node; ok false
// sends the op.
func (r *taskRun) recordInGo(req nodebridge.TurnTaskRunRequest) (*taskRecordState, bool) {
	if r.tasks == nil {
		return nil, false
	}
	raw, ok := recordEvent(req)
	if !ok {
		return nil, false
	}
	rec, ok := r.tasks.Adopt(r.taskID, taskFieldsOf(req.Base), taskFieldsOf(req.Fields))
	if !ok {
		return nil, false
	}
	r.mu.Lock()
	pushed := r.pushEvent(raw)
	r.mu.Unlock()
	if !pushed {
		// Node's map takes the same write from the op.
		return nil, false
	}
	r.recLogged.Do(func() { log.Printf("[task-run] subagent %s: record written in Go", r.taskID) })
	if len(req.Result) > 0 {
		// The run's end: Node's listeners and settle ran before the Task
		// call answers, as the op had them.
		r.fenceEvents()
	}
	return recordState(rec), true
}

// recordState is recordAnswer: {status?, createdAt, updatedAt}.
func recordState(rec *jsjson.Object) *taskRecordState {
	st := &taskRecordState{}
	raw := func(k string) []byte {
		v, ok := rec.Get(k)
		if !ok || jsjson.IsUndefined(v) {
			return nil
		}
		b, err := jsjson.Marshal(v)
		if err != nil {
			return nil
		}
		return b
	}
	st.Status, st.CreatedAt, st.UpdatedAt = raw("status"), raw("createdAt"), raw("updatedAt")
	return st
}
