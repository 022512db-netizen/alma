package turns

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/openaicompat"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// fakeTaskRun plays Node's /__alma_go/turn/task-run: it records each op and
// answers records with the status it was given.
type fakeTaskRun struct {
	mu     sync.Mutex
	ops    []nodebridge.TurnTaskRunRequest
	status string
	notes  []noteAt // task_event_test.go: pushes and fences, by the call they precede
}

type noteAt struct {
	at int
	s  string
}

func (f *fakeTaskRun) TurnTaskRun(_ context.Context, req nodebridge.TurnTaskRunRequest) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ops = append(f.ops, req)
	switch req.Op {
	case "record":
		for _, fl := range req.Fields {
			if fl.K == "status" {
				_ = json.Unmarshal(fl.V, &f.status)
			}
		}
		return taskJSON(jsjson.Obj("status", f.status, "createdAt", "c", "updatedAt", "u")), nil
	case "call":
		switch req.CallOp {
		case "validate":
			var v nodebridge.TurnValidateRequest
			_ = json.Unmarshal(req.Req, &v)
			return taskJSON(map[string]any{"success": true, "value": v.Input}), nil
		case "tool":
			return taskJSON(map[string]any{"output": "echoed hi"}), nil
		}
		return json.RawMessage(`{}`), nil
	case "finish":
		if len(req.Failure) > 0 {
			return json.RawMessage(`{"stack":"Error: boom\n    at x"}`), nil
		}
	}
	return json.RawMessage(`{}`), nil
}

type setupBridge struct{ setup nodebridge.TurnTaskResponse }

func (b *setupBridge) TurnTask(_ context.Context, req nodebridge.TurnTaskRequest) (*nodebridge.TurnTaskResponse, error) {
	r := b.setup
	return &r, nil
}

const taskRunCrew = `
INSERT INTO agent_missions VALUES ('mi1','th1','m1','t','o','running',NULL,'c','c');
INSERT INTO agent_runs (id, mission_id, task_id, agent_id, agent_name, spawned_by_handoff_id, execution_mode, status, input_summary, created_at, updated_at)
 VALUES ('ru1','mi1','task1','general-purpose','general-purpose','h1','general-purpose','queued','i','c','c');
INSERT INTO agent_handoffs (id, mission_id, to_agent_id, to_agent_name, to_run_id, status, packet, created_at, updated_at)
 VALUES ('h1','mi1','general-purpose','general-purpose','ru1','created','{}','c','c');
`

func taskRunTurn(t *testing.T, script ...func(http.ResponseWriter, http.Flusher)) (*turn, *fakeTaskRun, func() (string, string, string, string)) {
	t.Helper()
	db := routetest.DB(t, taskCrewSchema+taskRunCrew)
	l := &llm{script: script}
	srv := httptest.NewServer(http.HandlerFunc(l.handler))
	t.Cleanup(srv.Close)
	r := &Runner{DB: func() *sql.DB { return db }}
	r.Fetch = srv.Client().Do
	r.SubagentModel = func(*SubagentRequest) (provider.LanguageModel, error) {
		return openaicompat.New(openaicompat.Settings{Name: "test", BaseURL: srv.URL, APIKey: "k", Fetch: srv.Client().Do, IncludeUsage: true}).ChatModel("m"), nil
	}
	tr := &turn{r: r, p: &nodebridge.TurnPrepareResponse{TurnID: "turn1"}}
	crew := func() (run, out, handoff, result string) {
		var o, res *string
		if err := db.QueryRow(`SELECT r.status, r.output_summary, h.status, h.result_summary FROM agent_runs r JOIN agent_handoffs h ON h.id = r.spawned_by_handoff_id WHERE r.task_id = 'task1'`).Scan(&run, &o, &handoff, &res); err != nil {
			t.Fatal(err)
		}
		if o != nil {
			out = *o
		}
		if res != nil {
			result = *res
		}
		return
	}
	return tr, &fakeTaskRun{}, crew
}

func taskRunSetup(t *testing.T) *setupBridge {
	t.Helper()
	req, _ := json.Marshal(map[string]any{"runId": "task1", "threadId": "th1", "providerId": "p1", "modelId": "m", "systemPrompt": "sub", "prompt": "do it",
		"tools": []any{echoTool()}, "maxSteps": 5, "progress": true, "deltaThreadId": "th1", "deltaMessageId": "sm1"})
	return &setupBridge{setup: nodebridge.TurnTaskResponse{Request: req}}
}

func taskOps(f *fakeTaskRun) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, o := range f.ops {
		s := o.Op
		if o.Op == "call" {
			s += ":" + o.CallOp
		}
		if o.Op == "event" {
			var e struct{ Type, Text string }
			_ = json.Unmarshal(o.Event, &e)
			s += ":" + e.Type
			if e.Type == "tool" {
				s += "=" + e.Text
			}
		}
		out = append(out, s)
	}
	return out
}

func TestTaskRunForeground(t *testing.T) {
	tr, rb, crew := taskRunTurn(t,
		sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"echo","arguments":"{\"text\":\"hi\"}"}}]}`, ""),
			chunk(`{}`, "tool_calls"), usageChunk),
		sse(chunk(`{"role":"assistant","content":"all done"}`, ""), chunk(`{}`, "stop"), usageChunk),
	)
	fields := taskFields("id", "task1", "status", "created")
	out, handled, err := tr.runTask(context.Background(), taskRunSetup(t), rb, "task1", fields, false, "call0")
	if err != nil || !handled {
		t.Fatalf("handled %v err %v", handled, err)
	}
	if !out.Success || string(out.Result) != `"all done"` || string(out.Status) != `"completed"` {
		t.Fatalf("out = %+v", out)
	}
	got := strings.Join(taskOps(rb), " | ")
	want := `record | call:validate | call:tool | event:tool=✅ #1 echo {"text":"hi"}` + "\n→ echoed hi | finish | record"
	if !strings.Contains(got, "call:tool") || !strings.Contains(got, `event:tool=✅ #1 echo {"text":"hi"}`+"\n→ echoed hi") || !strings.HasPrefix(got, "record | ") || !strings.HasSuffix(got, "finish | record") {
		t.Fatalf("ops = %s\nwant like %s", got, want)
	}
	start := rb.ops[0]
	if !start.Start || len(start.Base) != 2 || start.Fields[0].K != "status" || string(start.Fields[0].V) != `"running"` {
		t.Errorf("start = %+v", start)
	}
	last := rb.ops[len(rb.ops)-1]
	var res map[string]any
	_ = json.Unmarshal(last.Result, &res)
	if res["success"] != true || res["result"] != "all done" || last.CrewResult {
		t.Errorf("result = %s crew %v", last.Result, last.CrewResult)
	}
	if run, o, h, r := crew(); run != "completed" || o != "all done" || h != "completed" || r != "all done" {
		t.Errorf("crew = %s %q %s %q", run, o, h, r)
	}
	if _, ok := tr.r.taskRuns.Load("task1"); ok {
		t.Error("the run's cancel is still registered")
	}
}

func TestTaskRunFailureAndEmpty(t *testing.T) {
	tr, rb, crew := taskRunTurn(t, func(w http.ResponseWriter, _ http.Flusher) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		w.Write([]byte(`{"error":{"message":"bad request here","type":"invalid_request_error"}}`))
	})
	out, handled, err := tr.runTask(context.Background(), taskRunSetup(t), rb, "task1", nil, false, "c")
	if err != nil || !handled {
		t.Fatalf("handled %v err %v", handled, err)
	}
	if out.Success || !strings.Contains(string(out.ErrorText), "bad request here") || string(out.Status) != `"failed"` {
		t.Fatalf("out = %+v", out)
	}
	last := rb.ops[len(rb.ops)-1]
	var res struct {
		Error   string
		Failure struct {
			Name, Stack   string
			ToolCallCount int
		}
	}
	_ = json.Unmarshal(last.Result, &res)
	if res.Failure.Stack != "Error: boom\n    at x" || res.Failure.Name == "" || res.Error != strings.Trim(string(out.ErrorText), `"`) {
		t.Errorf("result = %s", last.Result)
	}
	if run, o, h, _ := crew(); run != "failed" || !strings.Contains(o, "bad request here") || h != "failed" {
		t.Errorf("crew = %s %q %s", run, o, h)
	}

	// An empty answer says what the run did.
	tr, rb, _ = taskRunTurn(t, sse(chunk(`{"role":"assistant","content":""}`, ""), chunk(`{}`, "stop"), usageChunk))
	out, _, _ = tr.runTask(context.Background(), taskRunSetup(t), rb, "task1", nil, false, "c")
	if !out.Success || !strings.HasPrefix(string(out.Result), `"The subagent finished without writing a final answer. It ran no tools over 1 step(s). Finish reason: stop.`) {
		t.Errorf("empty = %s", out.Result)
	}
}

func TestTaskRunNoModelAndFallback(t *testing.T) {
	tr, rb, crew := taskRunTurn(t, sse())
	out, handled, err := tr.runTask(context.Background(), &setupBridge{setup: nodebridge.TurnTaskResponse{NoModel: true}}, rb, "task1", nil, false, "c")
	if err != nil || !handled || string(out.ErrorText) != `"`+taskNoModelError+`"` || string(out.Status) != `"failed"` {
		t.Fatalf("no model: %+v %v %v", out, handled, err)
	}
	if run, o, _, _ := crew(); run != "failed" || o != taskNoModelError {
		t.Errorf("crew = %s %q", run, o)
	}
	// Background: the answer has no Started.
	out, _, _ = tr.runTask(context.Background(), &setupBridge{setup: nodebridge.TurnTaskResponse{NoModel: true}}, rb, "task1", nil, true, "c")
	if out.Started || string(out.CreatedAt) != `"c"` {
		t.Errorf("background no model: %+v", out)
	}

	tr, rb, _ = taskRunTurn(t, sse())
	for _, s := range []nodebridge.TurnTaskResponse{{Fallback: true}, {Error: "x"}, {Request: json.RawMessage(`{"runId":"other"}`)}} {
		if _, handled, _ := tr.runTask(context.Background(), &setupBridge{setup: s}, rb, "task1", nil, false, "c"); handled {
			t.Errorf("%+v: handled", s)
		}
	}
	if len(rb.ops) != 0 {
		t.Errorf("a fallback wrote: %v", taskOps(rb))
	}
}

func TestTaskRunType(t *testing.T) {
	for in, want := range map[string]bool{
		`{"subagentType":"general-purpose"}`: true, `{"subagentType":"Explore"}`: true, `{"subagentType":"alma-operator"}`: true,
		`{"subagentType":"coder"}`: true, `{"subagentType":"coder","model":" "}`: true, `{"subagentType":"coder","model":"p:m"}`: true,
		`{"subagentType":"explore"}`: false, `{"subagentType":"harness"}`: false,
	} {
		if got := taskRunType(taskIn(t, in)); got != want {
			t.Errorf("%s = %v", in, got)
		}
	}
}

func TestDescribeTaskFailure(t *testing.T) {
	for _, c := range []struct {
		in        nodebridge.TurnError
		msg, name string
		abort     bool
	}{
		{nodebridge.TurnError{Message: "boom"}, "boom", "Error", false},
		{nodebridge.TurnError{}, "Subagent failed", "Error", false},
		{nodebridge.TurnError{Name: "AbortError", Message: "x"}, "Generation stopped", "AbortError", true},
		{nodebridge.TurnError{Name: "TypeError", Message: "request aborted"}, "Generation stopped", "TypeError", true},
		{nodebridge.TurnError{Message: "An error occurred.", Cause: &nodebridge.TurnError{Name: "SocketError", Code: "UND_ERR_SOCKET", Message: "other side closed"}},
			"An error occurred (the provider stream reported no detail — see failure.lastToolCall and the task log) ← SocketError [UND_ERR_SOCKET]: other side closed", "Error", false},
		{nodebridge.TurnError{Message: "m", Cause: &nodebridge.TurnError{Message: strings.Repeat("😀", 150)}}, "m ← Error: " + strings.Repeat("😀", 100), "Error", false},
	} {
		msg, abort, name := describeTaskFailure(&c.in)
		if msg != c.msg || abort != c.abort || name != c.name {
			t.Errorf("%+v = %q %v %q", c.in, msg, abort, name)
		}
	}
}

func TestDescribeEmptySubagentResult(t *testing.T) {
	got := describeEmptySubagentResult([]string{"Read", "Grep", "Read"}, "length", 3)
	want := "The subagent finished without writing a final answer. It ran 3 tool call(s) over 3 step(s): Read×2, Grep. Finish reason: length. That means it hit the output limit mid-thought — re-run with a narrower task. Treat this as an INCOMPLETE result: inspect what it changed, or re-run with a more specific instruction."
	if got != want {
		t.Errorf("got %s", got)
	}
}

// TestTaskRunStoppedMidStream: a subagent stopped mid-stream (Discord:
// iuengei) ends its run — the finish, the failed record — and the parent's
// answer carries the task id and how to resume it.
func TestTaskRunStoppedMidStream(t *testing.T) {
	streaming, release := make(chan struct{}), make(chan struct{})
	tr, rb, crew := taskRunTurn(t, func(w http.ResponseWriter, f http.Flusher) {
		io.WriteString(w, chunk(`{"role":"assistant","content":"working on"}`, ""))
		f.Flush()
		close(streaming)
		<-release // the stop cuts the stream first
	})
	t.Cleanup(func() { close(release) }) // before the server closes
	go func() {
		<-streaming
		for {
			if c, ok := tr.r.taskRuns.Load("task1"); ok {
				c.(context.CancelFunc)() // ServeSubagentReply's cancel
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	done := make(chan struct{})
	var out *nodebridge.TurnTaskResponse
	var handled bool
	var err error
	go func() {
		defer close(done)
		out, handled, err = tr.runTask(context.Background(), taskRunSetup(t), rb, "task1", nil, false, "call1")
	}()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("the stopped run never ended")
	}
	if err != nil || !handled || out.Aborted {
		t.Fatalf("handled %v err %v out %+v", handled, err, out)
	}
	if out.Success || string(out.ErrorText) != `"Generation stopped"` || string(out.Status) != `"failed"` {
		t.Fatalf("out = %+v", out)
	}
	// The run finished (Node ends the stream: subagent_message_completed)
	// and its record is failed, not running: resumable.
	ops := strings.Join(taskOps(rb), " | ")
	if !strings.HasSuffix(ops, "finish | record") {
		t.Fatalf("ops = %s", ops)
	}
	rb.mu.Lock()
	var fin nodebridge.TurnTaskRunRequest
	for _, o := range rb.ops {
		if o.Op == "finish" {
			fin = o
		}
	}
	status := rb.status
	rb.mu.Unlock()
	var failure struct{ IsAbort bool }
	_ = json.Unmarshal(fin.Failure, &failure)
	if !failure.IsAbort || status != "failed" {
		t.Errorf("failure %s status %q", fin.Failure, status)
	}
	if run, _, _, _ := crew(); run != "failed" {
		t.Errorf("crew run = %s", run)
	}
	if _, ok := tr.r.taskRuns.Load("task1"); ok {
		t.Error("the run's cancel is still registered")
	}
	ans := jsjson.MarshalString(taskAnswer("task1", false, out))
	if !strings.Contains(ans, `"taskId":"task1"`) || !strings.Contains(ans, `"status":"failed"`) || !strings.Contains(ans, `resume: \"task1\"`) {
		t.Errorf("answer = %s", ans)
	}
}
