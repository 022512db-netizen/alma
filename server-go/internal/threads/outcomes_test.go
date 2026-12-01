package threads

import (
	"context"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestTurnOutcomeLog mirrors threadFanout.test.ts 'records each ending from
// the turn-end broadcasts', plus the Map's order and cap.
func TestTurnOutcomeLog(t *testing.T) {
	var g outcomeLog
	ev := func(typ, js string, ms int64) {
		v, err := jsonx.Parse([]byte(js))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		g.onThreadEvent(typ, o, time.UnixMilli(ms))
	}
	ev("generation_completed", `{"threadId":"a","assistantMessageId":"m1"}`, 1)
	ev("generation_error", `{"threadId":"b","error":"boom"}`, 2)
	ev("generation_stopped", `{"threadId":"c"}`, 3)
	ev("thread_generating", `{"id":"a","isGenerating":false}`, 4)
	ev("generation_error", `{"threadId":"d","message":"from message"}`, 5)
	ev("generation_error", `{"threadId":"e","error":7}`, 6)
	want := map[string]TurnOutcome{
		"a": {Status: "done", At: 1, AssistantMessageID: "m1"},
		"b": {Status: "error", At: 2, Error: "boom"},
		"c": {Status: "stopped", At: 3},
		"d": {Status: "error", At: 5, Error: "from message"},
		"e": {Status: "error", At: 6},
	}
	for id, w := range want {
		if got, ok := g.get(id); !ok || got != w {
			t.Fatalf("%s: %+v %v, want %+v", id, got, ok, w)
		}
	}
	ev("thread_deleted", `{"id":"a"}`, 7)
	if _, ok := g.get("a"); ok {
		t.Fatal("thread_deleted kept the outcome")
	}
	g.forget("b")
	if _, ok := g.get("b"); ok {
		t.Fatal("forget kept the outcome")
	}
	// The error is cut at 2000 UTF-16 units; a cut inside a pair is unsure.
	long := ""
	for len(long) < 1999 {
		long += "x"
	}
	ev("generation_error", `{"threadId":"f","error":"`+long+`😀"}`, 8)
	if got, _ := g.get("f"); !got.Unsure || got.Error != long {
		t.Fatalf("split pair: %+v", got)
	}
	// OUTCOME_LOG_MAX: the oldest goes; a re-recorded id moves to the end.
	var h outcomeLog
	for i := 0; i < outcomeLogMax; i++ {
		h.record(string(rune('A'+i%26))+jsonx.MarshalString(i), TurnOutcome{Status: "done"})
	}
	first := "A" + jsonx.MarshalString(0)
	h.record(first, TurnOutcome{Status: "stopped"})
	h.record("new", TurnOutcome{Status: "done"})
	if _, ok := h.get(first); !ok {
		t.Fatal("a re-recorded id was evicted")
	}
	if _, ok := h.get("B" + jsonx.MarshalString(1)); ok {
		t.Fatal("the oldest was kept past the cap")
	}
	if h.l.Len() != outcomeLogMax {
		t.Fatalf("size %d", h.l.Len())
	}
}

// TestLocalHubTurnOutcomes: Go's hub records the endings it announces.
func TestLocalHubTurnOutcomes(t *testing.T) {
	r := newLocalHubRig(t)
	ctx := context.Background()
	if err := r.svc.Broadcast(ctx, "generation_completed", map[string]any{"threadId": "t1", "assistantMessageId": "m9"}, nil); err != nil {
		t.Fatal(err)
	}
	if o, ok := r.svc.TurnOutcome("t1"); !ok || o.Status != "done" || o.AssistantMessageID != "m9" || o.At == 0 {
		t.Fatalf("outcome %+v %v", o, ok)
	}
	if err := r.svc.Broadcast(ctx, "thread_deleted", map[string]any{"id": "t1"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.svc.TurnOutcome("t1"); ok {
		t.Fatal("thread_deleted kept the outcome")
	}
}
