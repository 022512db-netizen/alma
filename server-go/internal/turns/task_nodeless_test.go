package turns

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/openaicompat"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/tasks"
)

// nodeLessTaskTurn is a Node-less turn whose Task can run in Go: Go's
// begin, resolve, template, prompt and model, and Go's copy of the records.
func nodeLessTaskTurn(t *testing.T, env *TaskTemplateEnv, script ...func(http.ResponseWriter, http.Flusher)) (*turn, *sql.DB) {
	t.Helper()
	db := routetest.DB(t, subagentSchema+strings.Replace(taskCrewSchema, "CREATE TABLE chat_threads (id TEXT PRIMARY KEY);", "", 1))
	m := &tasks.Mirror{Dir: t.TempDir()}
	if !m.Seed(nil) {
		t.Fatal("seed")
	}
	l := &llm{script: script}
	srv := httptest.NewServer(http.HandlerFunc(l.handler))
	t.Cleanup(srv.Close)
	r := &Runner{DB: func() *sql.DB { return db }, Threads: &recThreads{}, Tasks: m, Rearview: &recRearview{},
		BgShells: func(nodebridge.TurnBashRequest) bool { return true }}
	r.Fetch = srv.Client().Do
	r.SubagentModel = func(*SubagentRequest) (provider.LanguageModel, error) {
		return openaicompat.New(openaicompat.Settings{Name: "test", BaseURL: srv.URL, APIKey: "k", Fetch: srv.Client().Do, IncludeUsage: true}).ChatModel("m"), nil
	}
	r.SubagentPrompt = func(context.Context, json.RawMessage) (string, error) { return "You are a subagent.", nil }
	r.TaskResolve = func(_ context.Context, in TaskResolveInput) (*TaskResolveResult, string, error) {
		return &TaskResolveResult{SubagentType: in.SubagentType}, "", nil
	}
	r.TaskTemplateEnv = func(context.Context) (*TaskTemplateEnv, error) { return env, nil }
	tr := templateTurn(env)
	tr.r = r
	root := t.TempDir()
	tr.p.TurnID, tr.p.ThreadID, tr.p.NodeLess = "turn1", "th", true
	tr.p.NativeTools.Root = root
	tr.p.NativeTools.Task = &nodebridge.TurnNativeTask{Run: true, Begin: &nodebridge.TurnNativeTaskBegin{WorkspacePath: root}}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tr.ctx, tr.cancel, tr.storageID = ctx, cancel, "th--p"
	return tr, db
}

func nodeLessTaskInput(typ string) *jsjson.Object {
	return jsjson.Obj("description", "Look around", "prompt", "read the config", "subagent_type", typ)
}

func crewRows(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM agent_runs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestNodeLessTask(t *testing.T) {
	if !localBridgeInGo() {
		t.Skip("Node-less turns are off here")
	}
	env := &TaskTemplateEnv{MaxSteps: 10}
	tr, db := nodeLessTaskTurn(t, env, sse(chunk(`{"role":"assistant","content":"all done"}`, ""), chunk(`{}`, "stop"), usageChunk))
	out, err := tr.nativeTask(context.Background(), localTaskBridge{tr}, tr.r.Tasks, nodeLessTaskInput("statusline-setup"), "call1")
	if err != nil {
		t.Fatalf("task: %v", err)
	}
	ans := jsText(out)
	if !strings.Contains(ans, `"status":"completed"`) || !strings.Contains(ans, `"result":"all done"`) || !strings.Contains(ans, `"message":"Agent completed successfully."`) {
		t.Fatalf("answer %s", ans)
	}
	id := out.(*jsjson.Object).GetString("taskId")
	text, ok := tr.r.Tasks.Get(id)
	if !ok || !strings.Contains(text, `"status":"completed"`) || !strings.Contains(text, `"subagentType":"statusline-setup"`) {
		t.Errorf("record %s", text)
	}
	if tr.r.Tasks.Running(id) {
		t.Error("still owned after the run")
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM agent_runs WHERE task_id = ?`, id).Scan(&status); err != nil || status != "completed" {
		t.Errorf("crew run %q %v", status, err)
	}
	if got := tr.r.Threads.(*recThreads).types(); !strings.Contains(got, "subagent_message_completed") {
		t.Errorf("broadcasts %s", got)
	}
}

// A run any part of which needs Node falls back before anything is written.
func TestNodeLessTaskFallsBack(t *testing.T) {
	if !localBridgeInGo() {
		t.Skip("Node-less turns are off here")
	}
	cases := []struct {
		name string
		typ  string
		env  TaskTemplateEnv
		mod  func(*turn)
		why  string // the wake's phrase (G450)
	}{
		// Bash and WebSearch without their blocks: tools Go does not run here.
		{name: "non-native tools", typ: "general-purpose", why: "Node-less setup: setup: tool Go does not run"},
		{name: "run_script", typ: "statusline-setup", env: TaskTemplateEnv{PTC: true}, why: "Node-less setup: setup: run_script on Node"},
		{name: "summary model", typ: "statusline-setup", mod: func(tr *turn) {
			tr.p.AutoCompactSettings = json.RawMessage(`{"enabled":true,"threshold":80,"summaryModel":"q:z"}`)
		}, why: "Node-less setup: summary model differs"},
		{name: "model not built", typ: "statusline-setup", mod: func(tr *turn) {
			tr.r.SubagentModel = func(*SubagentRequest) (provider.LanguageModel, error) { return nil, errors.New("no") }
		}, why: "Node-less setup: model not Go's"},
		{name: "unknown agent type", typ: "my-agent", why: "Node-less setup: not a run Go drives"},
		{name: "no Go begin", typ: "statusline-setup", mod: func(tr *turn) { tr.p.NativeTools.Task.Begin = nil }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := c.env
			tr, db := nodeLessTaskTurn(t, &env)
			if c.mod != nil {
				c.mod(tr)
			}
			_, err := tr.nativeTask(context.Background(), localTaskBridge{tr}, tr.r.Tasks, nodeLessTaskInput(c.typ), "call1")
			if !errors.Is(err, errNativeFallback) {
				t.Fatalf("err %v, want the fallback", err)
			}
			if c.why != "" && nodeWhyOf(err) != c.why {
				t.Errorf("why %q, want %q", nodeWhyOf(err), c.why)
			}
			if n := crewRows(t, db); n != 0 {
				t.Errorf("%d crew runs written", n)
			}
			if l := tr.r.Tasks.List(); l != "[]" {
				t.Errorf("records written: %s", l)
			}
		})
	}
}

func TestNodeLessTaskSwitch(t *testing.T) {
	if !nodeLessTaskInGo() {
		t.Fatal("on by default")
	}
	t.Setenv("ALMA_NODE_NODELESS_TASK", "1")
	if nodeLessTaskInGo() {
		t.Error("ALMA_NODE_NODELESS_TASK=1 keeps it on Node's shell")
	}
	resp, err := localTaskBridge{}.TurnTask(context.Background(), nodebridge.TurnTaskRequest{Op: "begin"})
	if err != nil || !resp.Fallback {
		t.Errorf("begin %+v %v", resp, err)
	}
	if _, err := (localTaskBridge{}).TurnTask(context.Background(), nodebridge.TurnTaskRequest{Op: "run"}); err == nil {
		t.Error("run answered without Node")
	}
}
