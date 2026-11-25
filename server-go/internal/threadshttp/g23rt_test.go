package threadshttp

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestG23IdleRT(t *testing.T) {
	db, _, svc := setupB26(t)
	thread(t, db, "t", "T", `{}`)
	thread(t, db, "tm", "TM", `{}`)
	exec(t, db, `UPDATE chat_threads SET model = 'p:m' WHERE id = 'tm'`)
	idle := true
	svc.NodeIdle = func() bool { return idle }
	var sent []string
	svc.ThreadSync = func(_ context.Context, typ string, data any) error {
		sent = append(sent, typ+" "+string(jsonx.Marshal(data)))
		return nil
	}
	ctx := context.Background()
	goal := jsonx.NewObject()
	goal.Set("condition", "c")
	body := func(s string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}
	for _, tc := range []struct {
		name, thread, body string
		created, goStarts  bool
		want               bool
	}{
		{"create, no model", "t", `{}`, true, false, true},
		{"create, a falsy model", "t", `{"model":""}`, true, false, true},
		{"create, a body model", "t", `{"model":"p:m"}`, true, false, false},
		{"create, a non-string model", "t", `{"model":42}`, true, false, false},
		{"create, the thread's model", "tm", `{}`, true, false, false},
		{"create, Go starts it", "tm", `{}`, true, true, true},
		{"create, no thread", "none", `{}`, true, false, true},
		{"pause, the thread's model", "tm", `{}`, false, false, true},
	} {
		sent = nil
		if got := svc.goalWrittenIdle(ctx, db, tc.thread, goal, body(tc.body), tc.created, tc.goStarts); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
		want := 0
		if tc.want {
			want = 1
		}
		if len(sent) != want || (want == 1 && sent[0] != `goal_updated {"threadId":"`+tc.thread+`","goal":{"condition":"c"}}`) {
			t.Errorf("%s: sent %q", tc.name, sent)
		}
	}

	sent = nil
	if !svc.loopWrittenIdle(ctx, "t", nil, false, false) || len(sent) != 0 {
		t.Fatalf("a stop of no loop: sent %q", sent)
	}
	if !svc.loopWrittenIdle(ctx, "t", body(`{"prompt":"p","stoppedAt":1}`), true, false) || strings.Join(sent, "|") != `loop_updated {"threadId":"t","loop":{"prompt":"p","stoppedAt":1}}` {
		t.Fatalf("a stop: sent %q", sent)
	}
	sent = nil
	if svc.loopWrittenIdle(ctx, "t", body(`{"prompt":"p"}`), true, true) || len(sent) != 0 {
		t.Fatalf("a start ran in Go: sent %q", sent)
	}

	t.Setenv("ALMA_NODE_GEN_LAZY_THREADSRT", "1")
	if svc.goalWrittenIdle(ctx, db, "t", goal, body(`{}`), false, false) || svc.loopWrittenIdle(ctx, "t", nil, false, false) {
		t.Fatal("the kill switch is ignored")
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_THREADSRT", "")
	idle = false
	if svc.goalWrittenIdle(ctx, db, "t", goal, body(`{}`), false, false) || svc.loopWrittenIdle(ctx, "t", nil, false, false) || len(sent) != 0 {
		t.Fatal("ran in Go with Node up")
	}

	// time clues: Go's reading while idle; one it cannot read goes to
	// Node, as does every one with Node up (no Node bridge here: deferred).
	idle = true
	read := make(chan string, 4)
	svc.IdleTimeClues = func(_ context.Context, id string) bool {
		read <- id
		return true
	}
	svc.timeClues(ctx, "m1", "test")
	if got := <-read; got != "m1" {
		t.Fatalf("read %q", got)
	}
	idle = false
	svc.timeClues(ctx, "m2", "test")
	select {
	case got := <-read:
		t.Fatalf("read %q in Go with Node up", got)
	default:
	}
}
