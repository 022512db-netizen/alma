package turns

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/tasks"
)

// localTaskTurn is a Node-less turn with Go's copy of the records, ready
// and stored in a temp dir.
func localTaskTurn(t *testing.T) (*turn, *recThreads, *recRearview, *[]nodebridge.TurnBashRequest, string) {
	t.Helper()
	db := routetest.DB(t, subagentSchema)
	dir := t.TempDir()
	m := &tasks.Mirror{Dir: dir}
	if !m.Seed(nil) {
		t.Fatal("seed")
	}
	th, rv := &recThreads{}, &recRearview{}
	var done []nodebridge.TurnBashRequest
	r := &Runner{DB: func() *sql.DB { return db }, Threads: th, Tasks: m, Rearview: rv,
		BgShells: func(req nodebridge.TurnBashRequest) bool { done = append(done, req); return true }}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tr := &turn{r: r, p: &nodebridge.TurnPrepareResponse{TurnID: "turn1", ThreadID: "th"}, ctx: ctx, cancel: cancel, storageID: "th--p"}
	return tr, th, rv, &done, dir
}

func pushLocal(t *testing.T, b localTaskSide, id, ev string) {
	t.Helper()
	if err := b.PushTaskEvent(context.Background(), id, "turn1", json.RawMessage(ev)); err != nil {
		t.Fatal(err)
	}
}

func recordOp(t *testing.T, b localTaskSide, req nodebridge.TurnTaskRunRequest) string {
	t.Helper()
	req.Op, req.TaskID = "record", "t1"
	out, err := b.TurnTaskRun(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestLocalTaskRunBackground(t *testing.T) {
	tr, th, rv, done, dir := localTaskTurn(t)
	b := localTaskSide{tr}
	pushLocal(t, b, "t1", `{"type":"setup","toolCallId":"call1","subagentMessageId":"subagent-t1-5","request":{"progress":true}}`)

	out := recordOp(t, b, nodebridge.TurnTaskRunRequest{Start: true, GoFinish: true, Background: true,
		Base: taskFields("id", "t1", "description", "Look around", "status", "running", "runInBackground", true, "parentThreadId", "th", "messages", []any{}, "createdAt", "c0", "updatedAt", "c0")})
	if !strings.Contains(out, `"status":"running"`) {
		t.Fatalf("record answer %s", out)
	}
	if !tr.r.Tasks.Running("t1") {
		t.Error("the run is not owned while it lives")
	}
	if got := strings.Join(rv.calls, "|"); got != "begin agent:t1 agent th" {
		t.Errorf("rearview %q", got)
	}

	pushLocal(t, b, "t1", `{"type":"added","message":{"id":"subagent-t1-5","role":"assistant","parts":[]}}`)
	pushLocal(t, b, "t1", `{"type":"delta","deltas":[{"type":"part_add","part":{"type":"tool-Bash","toolCallId":"b1","state":"input-available"}}]}`)
	pushLocal(t, b, "t1", `{"type":"bash_stream","toolCallId":"b1","stdout":"hi\n"}`)
	pushLocal(t, b, "t1", `{"type":"tool","text":"Bash: ls"}`)
	pushLocal(t, b, "t1", `{"type":"finish","end":{"rearview":[{"tool":"Bash","mark":"✓"}],"finalMessage":{"id":"subagent-t1-5","role":"assistant","parts":[{"type":"text","text":"done"}]}},"success":true,"finalText":"done"}`)
	if got := th.types(); got != "subagent_message_added,subagent_message_delta,subagent_message_delta,subagent_message_completed" {
		t.Errorf("broadcasts %s", got)
	}
	th.mu.Lock()
	bash := th.sent[2].data
	completed := th.sent[3].data
	th.mu.Unlock()
	if !strings.Contains(bash, `"deltas":[{"type":"tool_output_streaming","messageId":"subagent-t1-5","threadId":"th","seq":1,"partIndex":-1,"toolCallId":"b1","stream":{"stdout":"hi\n"}}]`) {
		t.Errorf("bash delta %s", bash)
	}
	if !strings.Contains(completed, `"finalMessage":{"id":"subagent-t1-5","role":"assistant","parts":[{"type":"text","text":"done"}]}`) {
		t.Errorf("completed %s", completed)
	}

	recordOp(t, b, nodebridge.TurnTaskRunRequest{Fields: taskFields("status", "completed", "result", "done"),
		Result: taskJSON(jsjson.Obj("success", true, "result", "  done  "))})
	if tr.r.Tasks.Running("t1") {
		t.Error("still owned after the end")
	}
	if _, ok := tr.r.localTaskRuns.Load("t1"); ok {
		t.Error("run state kept")
	}
	if got := strings.Join(rv.calls, "|"); got != "begin agent:t1 agent th|visit agent:t1 bash ✓|end agent:t1 ✓" {
		t.Errorf("rearview %q", got)
	}
	if len(*done) != 1 || (*done)[0].Op != "done" {
		t.Fatalf("completion %+v", *done)
	}
	if got := jsText((*done)[0].Completion); got != `{"threadId":"th","kind":"agent","id":"t1","label":"Look around","ok":true,"summary":"done"}` {
		t.Errorf("completion %s", got)
	}

	text, _ := tr.r.Tasks.Get("t1")
	if !strings.Contains(text, `"messages":[{"role":"tool","content":"Bash: ls","timestamp":"`) {
		t.Errorf("record %s", text)
	}
	logged, err := os.ReadFile(filepath.Join(dir, "logs", "t1.jsonl"))
	if err != nil || !strings.HasPrefix(string(logged), `{"role":"tool","content":"Bash: ls","timestamp":"`) || !strings.HasSuffix(string(logged), "\"}\n") {
		t.Errorf("log %q %v", logged, err)
	}
}

func TestLocalTaskRunFailureAndAbort(t *testing.T) {
	tr, th, rv, done, _ := localTaskTurn(t)
	b := localTaskSide{tr}
	var cancelled atomic.Bool
	tr.r.taskRuns.Store("t1", context.CancelFunc(func() { cancelled.Store(true) }))
	pushLocal(t, b, "t1", `{"type":"setup","toolCallId":"call1","subagentMessageId":"subagent-t1-5"}`)
	recordOp(t, b, nodebridge.TurnTaskRunRequest{Start: true, GoFinish: true,
		Base: taskFields("id", "t1", "status", "running", "parentThreadId", "th", "messages", []any{})})

	// The parent's stop stops the run.
	tr.abort()
	localWait(t, func() bool { return cancelled.Load() })

	pushLocal(t, b, "t1", `{"type":"added","message":{"id":"subagent-t1-5","role":"assistant","parts":[{"type":"tool-Read","toolCallId":"r1","state":"input-streaming"},{"type":"tool-Bash","toolCallId":"b1","state":"output-available"}]}}`)
	out, err := b.TurnTaskRun(context.Background(), nodebridge.TurnTaskRunRequest{Op: "finish", TaskID: "t1", End: json.RawMessage(`{}`),
		Failure: json.RawMessage(`{"name":"AbortError","message":"stopped","toolCallCount":3,"lastToolCall":{"name":"Read","state":"input-streaming"}}`), Stack: "at x"})
	if err != nil || string(out) != `{"stack":"at x"}` {
		t.Fatalf("finish %s %v", out, err)
	}
	text, _ := tr.r.Tasks.Get("t1")
	want := `{"role":"system","content":"❌ AbortError: stopped\nabort signal: aborted=true reason=AbortError: This operation was aborted\nlast tool call: #3 Read (input-streaming) \nat x"`
	if !strings.Contains(text, want) {
		t.Errorf("failure line %s", text)
	}
	th.mu.Lock()
	completed := th.sent[len(th.sent)-1]
	th.mu.Unlock()
	if completed.typ != "subagent_message_completed" || !strings.Contains(completed.data, `"parts":[{"type":"tool-Read","toolCallId":"r1","state":"output-error","errorText":"stopped"},{"type":"tool-Bash","toolCallId":"b1","state":"output-available"}]`) {
		t.Errorf("completed %+v", completed)
	}

	// A foreground run: no completion for the parent.
	recordOp(t, b, nodebridge.TurnTaskRunRequest{Fields: taskFields("status", "failed"), Result: taskJSON(jsjson.Obj("success", false, "error", "stopped"))})
	if len(*done) != 0 {
		t.Errorf("foreground completion %+v", *done)
	}
	if got := strings.Join(rv.calls, "|"); got != "begin agent:t1 agent th|end agent:t1 !" {
		t.Errorf("rearview %q", got)
	}
	if _, err := b.TurnTaskRun(context.Background(), nodebridge.TurnTaskRunRequest{Op: "call", TaskID: "t1", CallOp: "validate"}); err == nil {
		t.Error("a call answered without Node")
	}
}

func TestLocalTaskRunNoMessageFailure(t *testing.T) {
	tr, th, _, _, _ := localTaskTurn(t)
	b := localTaskSide{tr}
	pushLocal(t, b, "t1", `{"type":"setup","toolCallId":"call1","subagentMessageId":"subagent-t1-5"}`)
	recordOp(t, b, nodebridge.TurnTaskRunRequest{Start: true, Base: taskFields("id", "t1", "status", "running")})
	pushLocal(t, b, "t1", `{"type":"finish","end":{},"failure":{"name":"Error","message":"boom"}}`)
	text, _ := tr.r.Tasks.Get("t1")
	if !strings.Contains(text, `"content":"❌ Error: boom\nabort signal: aborted=false"`) {
		t.Errorf("failure line %s", text)
	}
	// No message yet: the stream still ends.
	if got := th.types(); got != "subagent_message_completed" {
		t.Errorf("broadcasts %s", got)
	}
}

func localWait(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
