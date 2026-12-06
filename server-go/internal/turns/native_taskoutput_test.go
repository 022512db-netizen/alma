package turns

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/tasks"
)

type consumedBridge struct {
	mu  sync.Mutex
	ids []string
}

func (b *consumedBridge) TurnBash(_ context.Context, req nodebridge.TurnBashRequest) (*nodebridge.TurnBashResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if req.Op == "consumed" {
		b.ids = append(b.ids, req.ID)
	}
	return &nodebridge.TurnBashResponse{}, nil
}

func (b *consumedBridge) got() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.ids...)
}

// waitGot returns the ids once n have arrived: bashNotify sends "consumed"
// through its async queue, so they land after taskOutputRun returns.
func (b *consumedBridge) waitGot(n int) []string {
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := b.got()
		if len(got) >= n || time.Now().After(deadline) {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func mirrorPush(t *testing.T, m *tasks.Mirror, body any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tasks.MirrorPath, strings.NewReader(string(raw))))
	if w.Code != 200 {
		t.Fatalf("push %d", w.Code)
	}
}

func taskRec(id, text string, running bool) map[string]any {
	return map[string]any{"id": id, "text": text, "listText": text, "running": running}
}

func taskOutIn(t *testing.T, s string) *jsjson.Object {
	t.Helper()
	v, err := jsjson.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	o, ok := nativeValidate("TaskOutput", v)
	if !ok {
		t.Fatalf("invalid %s", s)
	}
	return o
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestNativeTaskOutput(t *testing.T) {
	m := &tasks.Mirror{}
	bb := &consumedBridge{}
	mirrorPush(t, m, map[string]any{"snapshot": true, "records": []any{
		taskRec("done", `{"id":"done","status":"completed","result":{"success":true,"result":"the answer","completedAt":"x"},"createdAt":"c","updatedAt":"u"}`, false),
		taskRec("empty", `{"id":"empty","status":"failed","result":{"success":false,"result":"","error":"boom"},"createdAt":"c","updatedAt":"u"}`, false),
		taskRec("fg", `{"id":"fg","status":"running","createdAt":"c","updatedAt":"u"}`, false),
		taskRec("bg", `{"id":"bg","status":"running","createdAt":"c","updatedAt":"u"}`, true),
		taskRec("lone", `{"id":"lone","status":"completed","result":{"result":"\ud800"}}`, false),
		// Resumed after a failure, a record from before resume cleared it.
		taskRec("again", `{"id":"again","status":"running","result":{"success":false,"result":"","error":"Generation stopped"},"createdAt":"c","updatedAt":"u"}`, false),
	}})
	ctx := context.Background()

	out, err := taskOutputRun(ctx, m, bb, taskOutIn(t, `{"task_id":"done"}`), nil)
	if err != nil || jsonOf(t, out) != `{"task_id":"done","status":"completed","output":"the answer","error":null,"createdAt":"c","updatedAt":"u"}` {
		t.Fatalf("done: %s %v", jsonOf(t, out), err)
	}
	out, _ = taskOutputRun(ctx, m, bb, taskOutIn(t, `{"task_id":"empty"}`), nil)
	if jsonOf(t, out) != `{"task_id":"empty","status":"failed","output":null,"error":"boom","createdAt":"c","updatedAt":"u"}` {
		t.Fatalf("empty: %s", jsonOf(t, out))
	}
	// A run going again tells no error of the last one (Discord: SongRenShuo).
	out, _ = taskOutputRun(ctx, m, bb, taskOutIn(t, `{"task_id":"again","block":false}`), nil)
	if jsonOf(t, out) != `{"task_id":"again","status":"running","output":"Task is still running...","error":null,"createdAt":"c","updatedAt":"u"}` {
		t.Fatalf("again: %s", jsonOf(t, out))
	}
	// A foreground task in another turn: no agent to wait for.
	start := time.Now()
	out, _ = taskOutputRun(ctx, m, bb, taskOutIn(t, `{"task_id":"fg","timeout":60000}`), nil)
	if time.Since(start) > 5*time.Second || jsonOf(t, out) != `{"task_id":"fg","status":"running","output":"Task is still running...","error":null,"createdAt":"c","updatedAt":"u"}` {
		t.Fatalf("fg: %s", jsonOf(t, out))
	}
	if got := bb.waitGot(2); len(got) != 2 || got[0] != "done" || got[1] != "empty" {
		t.Fatalf("consumed %v", got)
	}

	// Not found, or a lone surrogate: Node's.
	for _, id := range []string{"nope", "lone"} {
		if _, err := taskOutputRun(ctx, m, bb, taskOutIn(t, `{"task_id":"`+id+`"}`), nil); !errors.Is(err, errNativeFallback) {
			t.Fatalf("%s: %v", id, err)
		}
	}

	// block:false does not wait.
	out, _ = taskOutputRun(ctx, m, bb, taskOutIn(t, `{"task_id":"bg","block":false}`), nil)
	if !strings.Contains(jsonOf(t, out), `"status":"running"`) {
		t.Fatalf("bg nonblocking: %s", jsonOf(t, out))
	}
	// A background agent: the wait ends when its result lands.
	go func() {
		time.Sleep(100 * time.Millisecond)
		mirrorPush(t, m, map[string]any{"records": []any{
			taskRec("bg", `{"id":"bg","status":"completed","result":{"success":true,"result":"bg out"},"createdAt":"c","updatedAt":"u2"}`, false),
		}})
	}()
	out, _ = taskOutputRun(ctx, m, bb, taskOutIn(t, `{"task_id":"bg","timeout":60000}`), nil)
	if jsonOf(t, out) != `{"task_id":"bg","status":"completed","output":"bg out","error":null,"createdAt":"c","updatedAt":"u2"}` {
		t.Fatalf("bg: %s", jsonOf(t, out))
	}
	// And at the timeout when it does not.
	mirrorPush(t, m, map[string]any{"records": []any{taskRec("bg2", `{"id":"bg2","status":"running"}`, true)}})
	start = time.Now()
	out, _ = taskOutputRun(ctx, m, bb, taskOutIn(t, `{"task_id":"bg2","timeout":50}`), nil)
	if d := time.Since(start); d < 40*time.Millisecond || d > 5*time.Second || jsonOf(t, out) != `{"task_id":"bg2","status":"running","output":"Task is still running...","error":null}` {
		t.Fatalf("bg2 after %v: %s", d, jsonOf(t, out))
	}

	// A steer ends a blocking wait: the user's message is answered now,
	// not after the task (X: @qsx08148863).
	mirrorPush(t, m, map[string]any{"records": []any{taskRec("bg3", `{"id":"bg3","status":"running"}`, true)}})
	var steer atomic.Bool
	go func() {
		time.Sleep(100 * time.Millisecond)
		steer.Store(true)
	}()
	start = time.Now()
	out, _ = taskOutputRun(ctx, m, bb, taskOutIn(t, `{"task_id":"bg3","timeout":60000}`), steer.Load)
	if d, js := time.Since(start), jsonOf(t, out); d > 5*time.Second || !strings.Contains(js, `"status":"running"`) || !strings.Contains(js, jsonOf(t, taskOutputSteered)) {
		t.Fatalf("bg3 after %v: %s", d, jsonOf(t, out))
	}
	// One already queued: no wait at all.
	start = time.Now()
	out, _ = taskOutputRun(ctx, m, bb, taskOutIn(t, `{"task_id":"bg3","timeout":60000}`), func() bool { return true })
	if d := time.Since(start); d > time.Second || !strings.Contains(jsonOf(t, out), "wait ended early") {
		t.Fatalf("bg3 queued after %v: %s", d, jsonOf(t, out))
	}
}
