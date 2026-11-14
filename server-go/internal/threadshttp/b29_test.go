package threadshttp

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// b29Node records the threads-rt ops and answers {status, body}.
type b29Node struct {
	mu   sync.Mutex
	ops  []*jsonx.Object
	resp func(op *jsonx.Object) *jsonx.Object
}

func (f *b29Node) call(_ context.Context, b *jsonx.Object) (*jsonx.Object, error) {
	f.mu.Lock()
	f.ops = append(f.ops, b)
	f.mu.Unlock()
	return f.resp(b), nil
}

func (f *b29Node) last(t *testing.T) *jsonx.Object {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.ops) == 0 {
		t.Fatal("Node was not called")
	}
	return f.ops[len(f.ops)-1]
}

func (f *b29Node) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.ops)
}

func statusBody(status float64, body map[string]any) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("status", status)
	b := jsonx.NewObject()
	for k, v := range body {
		b.Set(k, v)
	}
	o.Set("body", b)
	return o
}

func setupB29(t *testing.T) (*b29Node, map[string]bool, *Service, func(method, target, body string, status int) *jsonx.Object, func(method, target, body string)) {
	t.Helper()
	db, reg, svc := setupB26(t)
	settled(t, db)
	node := &b29Node{resp: func(*jsonx.Object) *jsonx.Object { return statusBody(200, map[string]any{"ok": true}) }}
	busy := map[string]bool{}
	obj := func(method, target, body string, status int) *jsonx.Object {
		return routetest.Obj(t, reg, method, target, body, status)
	}
	def := func(method, target, body string) { isDefer(t, reg, method, target, body) }
	// Without TURNS (Busy nil) every route is Node's.
	def("POST", "/api/threads/t/notify", `{"text":"hi"}`)
	def("POST", "/api/threads/batch-delete", `{"threadIds":["t"]}`)
	def("PUT", "/api/threads/t/goal", `{"condition":"c"}`)
	svc.Node = node.call
	svc.Busy = func(id string) bool { return busy[id] }
	svc.BusyIDs = func() []string {
		var out []string
		for id, b := range busy {
			if b {
				out = append(out, id)
			}
		}
		return out
	}
	return node, busy, svc, obj, def
}

// TestB29Notify: Go answers 409 for a thread its registry holds busy, and
// sends the idle case to Node's one-step write with goBusy false; anything
// Node judges (400, 404) is Node's.
func TestB29Notify(t *testing.T) {
	node, busy, _, obj, def := setupB29(t)
	def("POST", "/api/threads/t/notify", `{"text":"   "}`)                           // 400 is Node's
	def("POST", "/api/threads/t/notify", `{"text":7}`)                               // 400 is Node's
	def("POST", "/api/threads/t/notify", `{"text":"`+strings.Repeat("x", 8001)+`"}`) // too long
	def("POST", "/api/threads/t/notify", "{\"text\":\"\u00a0\ufeff\"}")              // JS trims both
	def("POST", "/api/threads/missing/notify", `{"text":"hi"}`)                      // 404 is Node's
	if node.count() != 0 {
		t.Fatalf("Node called %d times for deferred requests", node.count())
	}
	busy["t"] = true
	got := obj("POST", "/api/threads/t/notify", `{"text":"hi"}`, 409)
	if got.Val("error") != "Thread is generating" || node.count() != 0 {
		t.Fatalf("busy: %s, %d Node calls", jsonx.Marshal(got), node.count())
	}
	busy["t"] = false
	node.resp = func(*jsonx.Object) *jsonx.Object {
		return statusBody(200, map[string]any{"ok": true, "messageId": "m1"})
	}
	got = obj("POST", "/api/threads/t/notify", `{"text":"hi"}`, 200)
	if got.Val("messageId") != "m1" {
		t.Fatalf("idle: %s", jsonx.Marshal(got))
	}
	op := node.last(t)
	if op.Val("op") != "notify" || op.Val("threadId") != "t" || op.Val("goBusy") != false {
		t.Fatalf("op = %s", jsonx.Marshal(op))
	}
	// Node's re-check found a claim taken since: its 409 is relayed.
	node.resp = func(*jsonx.Object) *jsonx.Object {
		return statusBody(409, map[string]any{"error": "Thread is generating"})
	}
	obj("POST", "/api/threads/t/notify", `{"text":"hi"}`, 409)
}

// TestB29BatchDelete: Go hands Node every thread its registry holds busy.
func TestB29BatchDelete(t *testing.T) {
	node, busy, _, obj, _ := setupB29(t)
	busy["a"], busy["b"] = true, false
	node.resp = func(*jsonx.Object) *jsonx.Object {
		return statusBody(200, map[string]any{"deletedCount": 1.0, "deleted": []any{"t"}, "skipped": []any{"a"}})
	}
	got := obj("POST", "/api/threads/batch-delete", `{"threadIds":["a","t"]}`, 200)
	if got.Val("deletedCount") != 1.0 {
		t.Fatalf("got %s", jsonx.Marshal(got))
	}
	op := node.last(t)
	if op.Val("op") != "batch-delete" || !reflect.DeepEqual(op.Val("goBusy"), []string{"a"}) {
		t.Fatalf("op = %s", jsonx.Marshal(op))
	}
	body, _ := jsonx.AsObject(op.Val("body"))
	if body == nil || string(jsonx.Marshal(body.Val("threadIds"))) != `["a","t"]` {
		t.Fatalf("body = %s", jsonx.Marshal(op.Val("body")))
	}
	// Node's 400 is relayed as is.
	node.resp = func(*jsonx.Object) *jsonx.Object {
		return statusBody(400, map[string]any{"error": "threadIds or titlePattern is required"})
	}
	obj("POST", "/api/threads/batch-delete", `{}`, 400)
}

// TestB29Goal: Go's Busy for the thread reaches Node's goal write.
func TestB29Goal(t *testing.T) {
	node, busy, _, obj, _ := setupB29(t)
	node.resp = func(*jsonx.Object) *jsonx.Object {
		return statusBody(200, map[string]any{"started": false})
	}
	busy["t"] = true
	obj("PUT", "/api/threads/t/goal", `{"condition":"c","model":"p:m"}`, 200)
	if op := node.last(t); op.Val("op") != "goal-set" || op.Val("goBusy") != true || op.Val("threadId") != "t" {
		t.Fatalf("op = %s", jsonx.Marshal(op))
	}
	busy["t"] = false
	obj("PUT", "/api/threads/t/goal", `{"condition":"c"}`, 200)
	if op := node.last(t); op.Val("goBusy") != false {
		t.Fatalf("op = %s", jsonx.Marshal(op))
	}
}
