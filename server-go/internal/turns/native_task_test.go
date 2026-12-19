package turns

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/tasks"
)

const taskCrewSchema = `
CREATE TABLE chat_threads (id TEXT PRIMARY KEY);
CREATE TABLE agent_missions (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, root_message_id TEXT NOT NULL, title TEXT NOT NULL,
 objective TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'running', shared_summary TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE agent_runs (id TEXT PRIMARY KEY, mission_id TEXT NOT NULL, task_id TEXT NOT NULL UNIQUE, agent_id TEXT NOT NULL,
 agent_name TEXT NOT NULL, parent_run_id TEXT, spawned_by_handoff_id TEXT, execution_mode TEXT NOT NULL, model TEXT,
 status TEXT NOT NULL DEFAULT 'queued', input_summary TEXT NOT NULL, output_summary TEXT, created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL, harness_role TEXT, sprint_id TEXT, attempt_number INTEGER);
CREATE TABLE agent_handoffs (id TEXT PRIMARY KEY, mission_id TEXT NOT NULL, from_run_id TEXT, to_agent_id TEXT NOT NULL,
 to_agent_name TEXT NOT NULL, to_run_id TEXT, status TEXT NOT NULL DEFAULT 'created', packet TEXT NOT NULL, result_summary TEXT,
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
INSERT INTO chat_threads (id) VALUES ('th1');
`

type fakeTaskBridge struct {
	reqs  []nodebridge.TurnTaskRequest
	begin nodebridge.TurnTaskResponse
	run   nodebridge.TurnTaskResponse
}

func (b *fakeTaskBridge) TurnTask(_ context.Context, req nodebridge.TurnTaskRequest) (*nodebridge.TurnTaskResponse, error) {
	b.reqs = append(b.reqs, req)
	if req.Op == "begin" {
		r := b.begin
		return &r, nil
	}
	r := b.run
	return &r, nil
}

func sp(s string) *string { return &s }

func taskIn(t *testing.T, s string) *jsjson.Object {
	t.Helper()
	v, err := jsjson.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsjson.Object)
}

func taskTurn(t *testing.T) (*turn, *sql.DB, *tasks.Mirror) {
	t.Helper()
	db := routetest.DB(t, taskCrewSchema)
	m := &tasks.Mirror{}
	mirrorPush(t, m, map[string]any{"snapshot": true, "records": []any{
		taskRec("old", `{"id":"old","description":"d","prompt":"first","subagentType":"explore","runInBackground":true,"parentThreadId":"th1","status":"completed","createdAt":"c","updatedAt":"u","messages":[1]}`, false),
	}})
	tr := &turn{r: &Runner{DB: func() *sql.DB { return db }, Tasks: m}, p: &nodebridge.TurnPrepareResponse{TurnID: "turn1"}}
	return tr, db, m
}

func fieldsMap(fs []nodebridge.TurnTaskField) (keys []string, vals map[string]string) {
	vals = map[string]string{}
	for _, f := range fs {
		keys = append(keys, f.K)
		vals[f.K] = string(f.V)
	}
	return keys, vals
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestNativeTaskForeground(t *testing.T) {
	skipTaskOnWindows(t)
	tr, db, m := taskTurn(t)
	b := &fakeTaskBridge{
		begin: nodebridge.TurnTaskResponse{ThreadID: sp("th1"), ParentMessageID: sp("m1"), BoundaryThreadID: "th1", WorkspacePath: "/w",
			Resolved: &nodebridge.TurnTaskResolved{SubagentType: "general-purpose", Model: sp("p:pinned"), Agent: &nodebridge.TurnTaskAgent{ID: "developer", Name: "Developer", ExecutionMode: "general-purpose", ReasoningEffort: sp("high")}}},
		run: nodebridge.TurnTaskResponse{Success: true, Result: json.RawMessage(`"done it"`), Status: json.RawMessage(`"completed"`), CreatedAt: json.RawMessage(`"c1"`), UpdatedAt: json.RawMessage(`"u1"`)},
	}
	out, err := tr.nativeTask(context.Background(), b, m, taskIn(t, `{"description":"Build","prompt":"Build the thing","agent_id":"developer","model":"x:y"}`), "call1")
	if err != nil {
		t.Fatal(err)
	}
	if len(b.reqs) != 2 || !b.reqs[0].Resolve || string(b.reqs[0].Input) != `{"agent_id":"developer","model":"x:y","subagent_type":""}` {
		t.Fatalf("begin = %+v", b.reqs)
	}
	run := b.reqs[1]
	keys, vals := fieldsMap(run.Fields)
	if got := strings.Join(keys, ","); got != "id,description,prompt,subagentType,agentProfileId,agentProfileName,agentExecutionMode,missionId,runId,handoffId,model,reasoningEffort,resumeFrom,runInBackground,parentThreadId,parentMessageId,parentToolCallId,workspacePath,status,createdAt,updatedAt" {
		t.Errorf("keys = %s", got)
	}
	if !uuidRe.MatchString(run.TaskID) || vals["id"] != `"`+run.TaskID+`"` {
		t.Errorf("id = %s %s", run.TaskID, vals["id"])
	}
	for k, want := range map[string]string{"model": `"p:pinned"`, "reasoningEffort": `"high"`, "agentProfileId": `"developer"`, "status": `"created"`,
		"resumeFrom": "", "runInBackground": "", "parentToolCallId": `"call1"`, "workspacePath": `"/w"`, "parentMessageId": `"m1"`} {
		if vals[k] != want {
			t.Errorf("%s = %s, want %s", k, vals[k], want)
		}
	}
	var runID string
	db.QueryRow(`SELECT id FROM agent_runs WHERE task_id = ?`, run.TaskID).Scan(&runID)
	if runID == "" || vals["runId"] != `"`+runID+`"` || vals["missionId"] == "" || vals["handoffId"] == "" {
		t.Errorf("crew ids = %s %s %s (run %q)", vals["missionId"], vals["runId"], vals["handoffId"], runID)
	}
	want := `{"taskId":"` + run.TaskID + `","status":"completed","result":"done it","createdAt":"c1","updatedAt":"u1","message":"Agent completed successfully."}`
	if got := jsjson.MarshalString(out); got != want {
		t.Errorf("out = %s\nwant %s", got, want)
	}

	// A failed run.
	b.reqs = nil
	b.run = nodebridge.TurnTaskResponse{Result: json.RawMessage(`""`), ErrorText: json.RawMessage(`"boom"`), Status: json.RawMessage(`"failed"`), CreatedAt: json.RawMessage(`"c"`), UpdatedAt: json.RawMessage(`"u"`)}
	out, _ = tr.nativeTask(context.Background(), b, m, taskIn(t, `{"description":"Build","prompt":"p"}`), "call2")
	if got := jsjson.MarshalString(out); !strings.HasSuffix(got, `"status":"failed","error":"boom","createdAt":"c","updatedAt":"u","message":"Agent failed: boom"}`) {
		t.Errorf("failed out = %s", got)
	}
}

func TestNativeTaskBackgroundAndResume(t *testing.T) {
	skipTaskOnWindows(t)
	tr, _, m := taskTurn(t)
	b := &fakeTaskBridge{
		begin: nodebridge.TurnTaskResponse{ThreadID: sp("th1"), ParentMessageID: sp("m2"), WorkspacePath: "/w", Resolved: &nodebridge.TurnTaskResolved{SubagentType: "explore"}},
		run:   nodebridge.TurnTaskResponse{Started: true, CreatedAt: json.RawMessage(`"c"`), UpdatedAt: json.RawMessage(`"u"`)},
	}
	out, err := tr.nativeTask(context.Background(), b, m, taskIn(t, `{"description":"Look","prompt":"again","resume":"old","run_in_background":true}`), "call3")
	if err != nil {
		t.Fatal(err)
	}
	run := b.reqs[1]
	if run.TaskID != "old" || !run.Background {
		t.Fatalf("run = %+v", run)
	}
	keys, vals := fieldsMap(run.Fields)
	if got := strings.Join(keys, ","); got != "prompt,status,result,runInBackground,agentProfileId,agentProfileName,agentExecutionMode,missionId,runId,handoffId,parentThreadId,parentMessageId,parentToolCallId,updatedAt" {
		t.Errorf("resume keys = %s", got)
	}
	// The resumed agent is told its earlier instructions, then the follow-up (Discord: jujuxia).
	if !strings.Contains(vals["prompt"], `<instructions>\nfirst\n</instructions>`) || !strings.HasSuffix(vals["prompt"], `Follow-up instructions:\n\nagain"`) || vals["status"] != `"resumed"` || vals["runInBackground"] != "true" || vals["parentMessageId"] != `"m2"` {
		t.Errorf("resume vals = %v", vals)
	}
	want := `{"taskId":"old","status":"running","createdAt":"c","updatedAt":"u","message":"Agent started in background. If you have nothing else to do meanwhile, wait for it with TaskOutput (block: true) instead of ending your turn; the conversation resumes automatically when it finishes."}`
	if got := jsjson.MarshalString(out); got != want {
		t.Errorf("out = %s", got)
	}

	b.reqs = nil
	b.run = nodebridge.TurnTaskResponse{CreatedAt: json.RawMessage(`"c"`), UpdatedAt: json.RawMessage(`"u"`)}
	out, _ = tr.nativeTask(context.Background(), b, m, taskIn(t, `{"description":"Look","prompt":"p","run_in_background":true}`), "call4")
	if got := jsjson.MarshalString(out); !strings.Contains(got, `"status":"failed","error":"Failed to start background agent - no model available","createdAt":"c","updatedAt":"u","message":"Failed to start background agent."}`) {
		t.Errorf("not started = %s", got)
	}
}

func TestNativeTaskNodeKeeps(t *testing.T) {
	skipTaskOnWindows(t)
	tr, _, m := taskTurn(t)
	b := &fakeTaskBridge{begin: nodebridge.TurnTaskResponse{Resolved: &nodebridge.TurnTaskResolved{SubagentType: "explore"}}}
	for _, in := range []string{
		`{"description":"d","prompt":"p","handoff":{"harness":{"enabled":true}}}`,
		`{"description":"d","prompt":"p","resume":"unknown"}`,
		`{"description":"` + strings.Repeat("x", 70) + `😀def","prompt":"p"}`,
	} {
		b.reqs = nil
		if _, err := tr.nativeTask(context.Background(), b, m, taskIn(t, in), "c"); !errors.Is(err, errNativeFallback) || len(b.reqs) != 0 {
			t.Errorf("%s: err %v, %d calls", in, err, len(b.reqs))
		}
	}
	// A Node fallback answer from begin, before any record.
	b.begin = nodebridge.TurnTaskResponse{Fallback: true}
	if _, err := tr.nativeTask(context.Background(), b, m, taskIn(t, `{"description":"d","prompt":"p"}`), "c"); !errors.Is(err, errNativeFallback) {
		t.Errorf("fallback: %v", err)
	}
	// begin's error is the tool's error.
	b.begin = nodebridge.TurnTaskResponse{Error: `Managed agent "x" is unavailable or disabled.`}
	b.reqs = nil
	_, err := tr.nativeTask(context.Background(), b, m, taskIn(t, `{"description":"d","prompt":"p","agent_id":"x"}`), "c")
	var ne *nativeToolError
	if !errors.As(err, &ne) || ne.Msg != `Managed agent "x" is unavailable or disabled.` || len(b.reqs) != 1 {
		t.Errorf("error: %v", err)
	}
	// Go's resolver, when set, is used instead of Node's.
	tr.r.TaskResolve = func(_ context.Context, in TaskResolveInput) (*TaskResolveResult, string, error) {
		if in.ThreadID != "bt" || in.AgentID != "dev" {
			t.Errorf("resolve input = %+v", in)
		}
		return nil, "pinned error", nil
	}
	b.begin = nodebridge.TurnTaskResponse{BoundaryThreadID: "bt"}
	b.reqs = nil
	_, err = tr.nativeTask(context.Background(), b, m, taskIn(t, `{"description":"d","prompt":"p","agent_id":"dev"}`), "c")
	if !errors.As(err, &ne) || ne.Msg != "pinned error" || b.reqs[0].Resolve {
		t.Errorf("go resolve: %v %+v", err, b.reqs)
	}
	tr.r.TaskResolve = func(context.Context, TaskResolveInput) (*TaskResolveResult, string, error) {
		return nil, "", ErrTaskResolveNode
	}
	if _, err := tr.nativeTask(context.Background(), b, m, taskIn(t, `{"description":"d","prompt":"p"}`), "c"); !errors.Is(err, errNativeFallback) {
		t.Errorf("resolve node: %v", err)
	}
	// What Go would read differently from JS (a non-string, or a lone
	// surrogate decoded to U+FFFD) is resolved by Node's begin.
	b.begin = nodebridge.TurnTaskResponse{Error: "node resolved"}
	for _, in := range []string{
		`{"description":"d","prompt":"p","model":7}`,
		`{"description":"d","prompt":"p","agent_id":null}`,
		`{"description":"d","prompt":"p","agent_id":"a\ud800"}`,
	} {
		b.reqs = nil
		_, err = tr.nativeTask(context.Background(), b, m, taskIn(t, in), "c")
		if !errors.As(err, &ne) || ne.Msg != "node resolved" || len(b.reqs) != 1 || !b.reqs[0].Resolve {
			t.Errorf("%s: %v %+v", in, err, b.reqs)
		}
	}
}

// skipTaskOnWindows: Task ran in Node on Windows until G429; it is Go's
// there too now, so the tests run everywhere.
func skipTaskOnWindows(t *testing.T) { t.Helper() }

// A Task call's own max_steps or reasoning_effort is Go's (G428); only a
// value taskInputSchema refuses is Node's to answer.
func TestTaskNeedsNodeForOwnStepsAndEffort(t *testing.T) {
	skipTaskOnWindows(t)
	call := func(kv ...any) *jsjson.Object {
		return jsjson.Obj(append([]any{"description", "d", "prompt", "p", "subagent_type", "general-purpose"}, kv...)...)
	}
	if taskNeedsNode(call()) {
		t.Fatal("a plain call is Go's")
	}
	for _, c := range []struct {
		k    string
		v    any
		why  string
		want int
	}{
		{"max_steps", 250.0, "", 250},
		{"max_steps", " 40 ", "", 40},
		{"max_steps", 3.0, "", 10},
		{"max_steps", 9999.0, "", 500},
		{"max_steps", 0.0, "max_steps", 0},
		{"max_steps", "high", "max_steps", 0},
		{"max_steps", nil, "max_steps", 0},
		{"reasoning_effort", "high", "", 0},
		{"reasoning_effort", "turbo", "reasoning_effort", 0},
		{"reasoning_effort", nil, "reasoning_effort", 0},
	} {
		in := call(c.k, c.v)
		if got := taskNodeWhy(in); got != c.why {
			t.Errorf("%s=%v: why %q, want %q", c.k, c.v, got, c.why)
		}
		if n, ok := taskCallSteps(in); c.k == "max_steps" && ok && n != c.want {
			t.Errorf("%s=%v: steps %d, want %d", c.k, c.v, n, c.want)
		}
	}
}

// A resume tells the agent what it was asked and what it answered, as
// taskManager.ts resumedTaskPrompt does: the same text for the same record
// (Discord: jujuxia, issue #786).
func TestResumedTaskPrompt(t *testing.T) {
	rec := func(js string) *jsjson.Object {
		v, err := jsjson.DecodeString(js)
		if err != nil {
			t.Fatal(err)
		}
		return v.(*jsjson.Object)
	}
	done := rec(`{"prompt":"card 7Q, seal OWL; return the card and 6*7","result":{"success":true,"result":"7Q 42","completedAt":"c"}}`)
	want := "You are continuing your own earlier run of this task. Below is what you were asked then and what you answered; treat it as your memory of that run.\n\n" +
		"<earlier_run>\n<instructions>\ncard 7Q, seal OWL; return the card and 6*7\n</instructions>\n<your_answer>\n7Q 42\n</your_answer>\n</earlier_run>\n\n" +
		"Follow-up instructions:\n\nthe card, the seal, and your product + 5"
	if got := resumedTaskPrompt(done.GetString("prompt"), done, "the card, the seal, and your product + 5"); got != want {
		t.Errorf("completed:\n%s\nwant\n%s", got, want)
	}
	failed := rec(`{"prompt":"p","result":{"success":false,"result":"","error":"boom","completedAt":"c"}}`)
	if got := resumedTaskPrompt("p", failed, "go on"); !strings.Contains(got, "<how_it_ended>\nThe run stopped before it finished: boom\n") {
		t.Errorf("failed: %s", got)
	}
	if got := resumedTaskPrompt("  ", done, "go on"); got != "go on" {
		t.Errorf("no earlier prompt: %q", got)
	}
	long := rec(`{"result":{"success":true,"result":"` + strings.Repeat("a", resumeAnswerLimit+5) + `"}}`)
	if got := resumedTaskPrompt("p", long, "f"); !strings.Contains(got, strings.Repeat("a", resumeAnswerLimit)+"\n[…cut]\n</your_answer>") || strings.Contains(got, strings.Repeat("a", resumeAnswerLimit+1)) {
		t.Error("a long answer is not cut at the limit")
	}
}
