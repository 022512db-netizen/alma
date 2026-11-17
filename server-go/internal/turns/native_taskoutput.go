package turns

// TaskOutput (electron/tools/taskOutput.ts) on the Go server's copy of
// taskManager's records (internal/tasks, pushed by go-tasks-mirror.ts).
// A task the copy does not hold yet (a push still on its way), or a record
// Go cannot reproduce exactly, goes to Node.

import (
	"context"
	"regexp"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/tasks"
)

// loneSurrogate: JSON.stringify escapes only lone surrogates, which Go's
// decoder would turn into U+FFFD.
var loneSurrogate = regexp.MustCompile(`\\u[dD][89a-fA-F]`)

func taskRecord(m *tasks.Mirror, id string) (*jsjson.Object, bool) {
	text, found := m.Get(id)
	if !found || loneSurrogate.MatchString(text) {
		return nil, false
	}
	v, err := jsjson.DecodeString(text)
	if err != nil {
		return nil, false
	}
	o, ok := v.(*jsjson.Object)
	return o, ok
}

func taskOutputRun(ctx context.Context, m *tasks.Mirror, bb BashBridge, in *jsjson.Object) (any, error) {
	id := in.GetString("task_id")
	task, ok := taskRecord(m, id)
	if !ok {
		// Not in the copy (Node answers not_found, its records may be newer)
		// or not reproducible here.
		return nil, errNativeFallback
	}
	block, _ := in.Get("block")
	if block == true {
		status, _ := task.Get("status")
		if status == "running" || m.Running(id) {
			timeout, _ := in.Get("timeout")
			ms, _ := timeout.(float64)
			m.WaitAgent(ctx, id, time.Duration(ms*float64(time.Millisecond)))
			if t, ok := taskRecord(m, id); ok {
				task = t
			} else {
				return nil, errNativeFallback
			}
		}
	}
	status, hasStatus := task.Get("status")
	if status == "completed" || status == "failed" {
		bashNotify(bb, nodebridge.TurnBashRequest{Op: "consumed", ID: id})
	}
	out := jsjson.NewObject()
	out.Set("task_id", id)
	if hasStatus {
		out.Set("status", status)
	}
	setTimes := func() {
		// undefined is left out, as JSON.stringify does.
		for _, k := range []string{"createdAt", "updatedAt"} {
			if v, ok := task.Get(k); ok {
				out.Set(k, v)
			}
		}
	}
	if res, _ := task.Get("result"); jsTruthy(res) {
		r, _ := res.(*jsjson.Object)
		var result, errv any
		if r != nil {
			result, _ = r.Get("result")
			errv, _ = r.Get("error")
		}
		if !jsTruthy(result) {
			result = nil
		}
		if !jsTruthy(errv) {
			errv = nil
		}
		out.Set("output", result)
		out.Set("error", errv)
		setTimes()
		return out, nil
	}
	var output any
	if status == "running" {
		output = "Task is still running..."
	}
	out.Set("output", output)
	out.Set("error", nil)
	setTimes()
	return out, nil
}
