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

// A steer while the turn waits on a foreground run moves the run to the
// background (Discord, 2026-11-22: a message sent while `developer` worked
// sat on "thinking" until the developer was done): the Task call answers
// at once, the run goes on, and its result goes out as a background one.
func TestTaskRunPromotedBySteer(t *testing.T) {
	defer func(d time.Duration) { taskSteerPoll = d }(taskSteerPoll)
	taskSteerPoll = 5 * time.Millisecond
	streaming, release := make(chan struct{}), make(chan struct{})
	tr, rb, crew := taskRunTurn(t, func(w http.ResponseWriter, f http.Flusher) {
		io.WriteString(w, chunk(`{"role":"assistant","content":"working on"}`, ""))
		f.Flush()
		close(streaming)
		<-release
		io.WriteString(w, chunk(`{"content":" it, done"}`, ""))
		io.WriteString(w, chunk(`{}`, "stop"))
		io.WriteString(w, usageChunk)
		io.WriteString(w, "data: [DONE]\n\n")
	})
	var steered sync.Mutex
	queue := map[string][]string{}
	tr.p.ThreadID = "th1"
	tr.r.SteerQueue = func(threadID string) []string {
		steered.Lock()
		defer steered.Unlock()
		return queue[threadID]
	}
	go func() {
		<-streaming
		steered.Lock()
		queue["th2"] = []string{"other thread"}
		steered.Unlock()
		time.Sleep(30 * time.Millisecond) // another thread's steer: not this run's
		steered.Lock()
		queue["th1"] = []string{"m-steer"}
		steered.Unlock()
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
		close(release)
		t.Fatal("the steer never freed the turn")
	}
	if err != nil || !handled || !out.Promoted || string(out.Status) != `"running"` {
		close(release)
		t.Fatalf("handled %v err %v out %+v", handled, err, out)
	}
	if _, ok := tr.r.taskRuns.Load("task1"); !ok {
		t.Error("the promoted run's cancel is gone: TaskStop cannot reach it")
	}
	rb.mu.Lock()
	var promote *nodebridge.TurnTaskRunRequest
	for i, o := range rb.ops {
		for _, f := range o.Fields {
			if f.K == "runInBackground" && string(f.V) == "true" {
				promote = &rb.ops[i]
			}
		}
	}
	rb.mu.Unlock()
	if promote == nil || !promote.Background {
		close(release)
		t.Fatalf("no runInBackground record: %s", strings.Join(taskOps(rb), " | "))
	}
	ans := jsjson.MarshalString(taskAnswer("task1", false, out))
	if !strings.Contains(ans, `"status":"running"`) || !strings.Contains(ans, "moved to the background") || strings.Contains(ans, `"result"`) {
		t.Errorf("answer = %s", ans)
	}

	// The run goes on to its result, written as a background run's.
	close(release)
	deadline := time.Now().Add(8 * time.Second)
	for {
		if _, ok := tr.r.taskRuns.Load("task1"); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the promoted run never ended")
		}
		time.Sleep(5 * time.Millisecond)
	}
	rb.mu.Lock()
	last := rb.ops[len(rb.ops)-1]
	status := rb.status
	rb.mu.Unlock()
	var res map[string]any
	_ = json.Unmarshal(last.Result, &res)
	if res["success"] != true || res["result"] != "working on it, done" || !last.Background || status != "completed" {
		t.Errorf("last = %+v result %s status %q", last, last.Result, status)
	}
	if run, o, _, _ := crew(); run != "completed" || o != "working on it, done" {
		t.Errorf("crew = %s %q", run, o)
	}
}

// A run that finished before the steer is answered with its result.
func TestTaskRunSteerAfterResult(t *testing.T) {
	run := &taskRun{taskID: "task1"}
	run.finished = true
	if _, ok := run.promote(); ok {
		t.Fatal("a finished run was promoted")
	}
}

// Without a steer queue (or a thread), the run is waited on as before.
func TestTaskRunNoSteerQueue(t *testing.T) {
	tr := &turn{r: &Runner{}, p: &nodebridge.TurnPrepareResponse{ThreadID: "th1"}}
	if tr.steerPending() != nil {
		t.Error("no queue, yet a probe")
	}
	tr.r.SteerQueue = func(string) []string { return []string{"x"} }
	tr.p.ThreadID = ""
	if tr.steerPending() != nil {
		t.Error("no thread, yet a probe")
	}
}

// A foreground subagent actively emitting tool/bash activity resets the parent
// turn's watchdog so long-running builds do not falsely hit the 600s timeout
// (Discord: SongRenShuo).
func TestTaskRunForegroundActivityResetsParentWatchdog(t *testing.T) {
	tr, rb, _ := taskRunTurn(t,
		sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"echo","arguments":"{\"text\":\"step1\"}"}}]}`, ""),
			chunk(`{}`, "tool_calls"), usageChunk),
		sse(chunk(`{"role":"assistant","content":"finished cleanly"}`, ""), chunk(`{}`, "stop"), usageChunk),
	)
	turnCtx, turnCancel := context.WithCancel(context.Background())
	defer turnCancel()
	tr.ctx, tr.cancel = turnCtx, turnCancel

	iterCtx, iterCancel := context.WithCancel(turnCtx)
	defer iterCancel()
	// Short 180ms tool timeout; tool call sleeps 260ms total while emitting
	// activity heartbeats every 50ms. Without watchdog resets, this would abort.
	wd := newWatchdog(&nodebridge.TurnPrepareResponse{StreamTimeoutMs: 180, ToolTimeoutMs: 180}, iterCancel, nil, nil)
	wd.setInTool(true)
	tr.mu.Lock()
	tr.wd = wd
	tr.mu.Unlock()
	wd.reset()
	defer wd.stop()

	rbWrap := &activityTaskRunBridge{
		inner: rb,
		onToolCall: func() {
			for i := 0; i < 5; i++ {
				time.Sleep(50 * time.Millisecond)
				tr.mu.Lock()
				r := tr.fgTasks["task1"]
				tr.mu.Unlock()
				if r != nil {
					r.noteActivity()
				}
			}
		},
	}

	fields := taskFields("id", "task1", "status", "created")
	out, handled, err := tr.runTask(iterCtx, taskRunSetup(t), rbWrap, "task1", fields, false, "call0")
	if err != nil || !handled {
		t.Fatalf("handled %v err %v", handled, err)
	}
	if wd.hasFired() {
		t.Fatal("parent watchdog fired despite active subagent heartbeats")
	}
	if !out.Success || string(out.Result) != `"finished cleanly"` {
		t.Fatalf("out = %+v", out)
	}
}

type activityTaskRunBridge struct {
	inner      *fakeTaskRun
	onToolCall func()
}

func (a *activityTaskRunBridge) TurnTaskRun(ctx context.Context, req nodebridge.TurnTaskRunRequest) (json.RawMessage, error) {
	if req.Op == "call" && req.CallOp == "tool" && a.onToolCall != nil {
		a.onToolCall()
	}
	return a.inner.TurnTaskRun(ctx, req)
}

// When the parent stream watchdog DOES fire while a foreground subagent is
// still working, the subagent is promoted to background (not killed), the
// answer names its taskId + TaskOutput(block: true), and the subagent keeps
// running to completion as a background run (Discord: SongRenShuo).
func TestTaskRunForegroundTimeoutPromotesAndReturnsTaskID(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	tr, rb, crew := taskRunTurn(t, func(w http.ResponseWriter, fl http.Flusher) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl.Flush()
		close(started)
		<-release
		sse(chunk(`{"role":"assistant","content":"built apk"}`, ""), chunk(`{}`, "stop"), usageChunk)(w, fl)
	})
	turnCtx, turnCancel := context.WithCancel(context.Background())
	defer turnCancel()
	tr.ctx, tr.cancel = turnCtx, turnCancel

	iterCtx, iterCancel := context.WithCancel(turnCtx)
	defer iterCancel()
	wd := newWatchdog(&nodebridge.TurnPrepareResponse{StreamTimeoutMs: 60, ToolTimeoutMs: 60}, iterCancel, nil, nil)
	wd.setInTool(true)
	tr.mu.Lock()
	tr.wd = wd
	tr.mu.Unlock()
	defer wd.stop()

	type res struct {
		out     *nodebridge.TurnTaskResponse
		handled bool
		err     error
	}
	done := make(chan res, 1)
	go func() {
		out, handled, err := tr.runTask(iterCtx, taskRunSetup(t), rb, "task1", taskFields("id", "task1", "status", "created"), false, "call0")
		done <- res{out, handled, err}
	}()
	<-started
	// Arm watchdog and wait for it to fire on silence.
	wd.reset()

	var r res
	select {
	case r = <-done:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("foreground task did not detach on watchdog timeout")
	}
	if r.err != nil || !r.handled || !r.out.Promoted || !r.out.TimedOut {
		close(release)
		t.Fatalf("timeout detach: handled=%v err=%v out=%+v", r.handled, r.err, r.out)
	}
	ans := jsjson.MarshalString(taskAnswer("task1", false, r.out))
	if !strings.Contains(ans, `"taskId":"task1"`) || !strings.Contains(ans, `TaskOutput(task_id: \"task1\", block: true)`) {
		close(release)
		t.Fatalf("answer missing taskId/TaskOutput hint: %s", ans)
	}
	// Subagent must still be registered and alive; now release it and verify it
	// finishes as a background run (so completion notifies parent thread).
	if _, ok := tr.r.taskRuns.Load("task1"); !ok {
		close(release)
		t.Fatal("promoted subagent was unexpectedly cancelled")
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := tr.r.taskRuns.Load("task1"); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout-promoted subagent never completed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	rb.mu.Lock()
	last := rb.ops[len(rb.ops)-1]
	rb.mu.Unlock()
	var finalRes map[string]any
	_ = json.Unmarshal(last.Result, &finalRes)
	if finalRes["success"] != true || finalRes["result"] != "built apk" || !last.Background {
		t.Fatalf("final record = %+v result=%s", last, last.Result)
	}
	if runStatus, outSum, _, _ := crew(); runStatus != "completed" || outSum != "built apk" {
		t.Fatalf("crew = %s %q", runStatus, outSum)
	}
}

// Explicit user Stop (tr.abort()) still cancels a running foreground subagent
// instead of promoting it to background.
func TestTaskRunUserAbortStillCancelsForeground(t *testing.T) {
	started := make(chan struct{})
	tr, rb, _ := taskRunTurn(t, func(w http.ResponseWriter, fl http.Flusher) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl.Flush()
		close(started)
		<-w.(http.CloseNotifier).CloseNotify()
	})
	turnCtx, turnCancel := context.WithCancel(context.Background())
	tr.ctx, tr.cancel = turnCtx, turnCancel

	done := make(chan *nodebridge.TurnTaskResponse, 1)
	go func() {
		out, _, _ := tr.runTask(turnCtx, taskRunSetup(t), rb, "task1", taskFields("id", "task1", "status", "created"), false, "call0")
		done <- out
	}()
	<-started
	tr.abort()
	select {
	case out := <-done:
		if !out.Aborted || out.Promoted {
			t.Fatalf("expected Aborted=true Promoted=false, got %+v", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("user abort did not cancel foreground task")
	}
}
