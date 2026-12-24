package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestTkTaskStatusInfoReadsCamelAndSnakeTaskID(t *testing.T) {
	snake := tkTaskStatusInfo(json.RawMessage(`{"status":"running","task_id":"t-snake","updatedAt":"2026-12-15T00:00:00Z"}`))
	if snake == nil || snake.taskID != "t-snake" || snake.status != "running" {
		t.Fatalf("snake_case task_id: %+v", snake)
	}
	camel := tkTaskStatusInfo(json.RawMessage(`{"status":"running","taskId":"t-camel","updatedAt":"2026-12-15T00:00:00Z"}`))
	if camel == nil || camel.taskID != "t-camel" || camel.status != "running" {
		t.Fatalf("camelCase taskId: %+v", camel)
	}
}

// A Task call answers fine while the agent it ran failed: the card says so
// (Discord: watsonldac).
func TestTkTaskShownStateReadsTheAgentsFailure(t *testing.T) {
	info := func(s string) *tkTaskStatus { return tkTaskStatusInfo(json.RawMessage(s)) }
	live := func(s string) *tkLive { return &tkLive{task: &api.TkTask{Status: s}} }
	for _, tc := range []struct {
		name, state string
		info        *tkTaskStatus
		live        *tkLive
		want        string
	}{
		{"done", "output-available", info(`{"status":"completed","taskId":"t"}`), nil, "output-available"},
		{"no status", "output-available", info(`{"result":"ok"}`), nil, "output-available"},
		{"failed", "output-available", info(`{"status":"failed","taskId":"t","error":"no model"}`), nil, "output-error"},
		{"failed later", "output-available", info(`{"status":"running","taskId":"t"}`), live("failed"), "output-error"},
		{"resumed since", "output-available", info(`{"status":"failed","taskId":"t"}`), live("completed"), "output-available"},
		{"still running", "input-available", info(`{"status":"failed","taskId":"t"}`), nil, "input-available"},
	} {
		if got := tkTaskShownState(tc.state, tc.info, tc.live); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestTkResumeErrorMessageIncludesServerDetail(t *testing.T) {
	msg := tkResumeErrorMessage(&api.Error{Status: 409, Message: "Thread is currently generating. Stop it before resuming a subagent."})
	if !strings.Contains(msg, "Thread is currently generating. Stop it before resuming a subagent.") {
		t.Fatalf("expected server detail in resume error message, got %q", msg)
	}
	plain := tkResumeErrorMessage(errors.New("connection refused"))
	if !strings.Contains(plain, "connection refused") {
		t.Fatalf("expected underlying error text, got %q", plain)
	}
	if empty := tkResumeErrorMessage(nil); empty == "" {
		t.Fatal("expected non-empty fallback message")
	}
}

func TestTkApplyResumedPartClearsErrorImmediately(t *testing.T) {
	a, ts := liveApp()
	var taskPart api.Part
	if err := json.Unmarshal([]byte(`{"type":"tool-Task","toolCallId":"call-1","state":"output-error","errorText":"Generation stopped","input":{"description":"Inspect"}}`), &taskPart); err != nil {
		t.Fatal(err)
	}
	m := api.Message{
		ID:       "t1--a1",
		ThreadID: "t1",
		Message:  api.UIMessage{ID: "a1", Role: "assistant", Parts: []api.Part{taskPart}},
	}
	ts.data.Messages = []api.Message{m}
	ts.accs[m.ID] = api.NewAccumulator(m)

	a.tkApplyResumedPart("t1", m.ID, "call-1", &api.TkTask{
		ID:        "task-resumed-1",
		Status:    "running",
		UpdatedAt: "2026-12-15T01:00:00.000Z",
	})

	got := ts.data.Messages[0].Message.Parts[0]
	if got.State != "input-available" || got.ErrorText != "" {
		t.Fatalf("expected running part with cleared errorText, got state=%q errorText=%q", got.State, got.ErrorText)
	}
	info := tkTaskStatusInfo(got.Output)
	if info == nil || info.taskID != "task-resumed-1" || info.status != "running" {
		t.Fatalf("expected output with resumed taskId, got %+v raw=%s", info, got.Output)
	}

	// If WebSocket already completed the same resumed run, a late optimistic patch must not regress it.
	var donePart api.Part
	if err := json.Unmarshal([]byte(`{"type":"tool-Task","toolCallId":"call-1","state":"output-available","input":{"description":"Inspect"},"output":{"taskId":"task-resumed-1","status":"completed","result":"all done"}}`), &donePart); err != nil {
		t.Fatal(err)
	}
	a.onMessage(api.Message{
		ID:       m.ID,
		ThreadID: "t1",
		Message:  api.UIMessage{ID: "a1", Role: "assistant", Parts: []api.Part{donePart}},
	}, false)
	a.tkApplyResumedPart("t1", m.ID, "call-1", &api.TkTask{
		ID:     "task-resumed-1",
		Status: "running",
	})
	if st := ts.data.Messages[0].Message.Parts[0].State; st != "output-available" {
		t.Fatalf("optimistic patch regressed completed resumed task: %q", st)
	}
}

func TestTkResumeAgentTaskClientDecodeAndError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method %s", r.Method)
		}
		switch r.URL.Path {
		case "/api/agents/tasks/ok-1/resume":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"task":{"id":"new-1","status":"running","updatedAt":"2026-12-15T01:00:00.000Z"}}`))
		case "/api/agents/tasks/busy-1/resume":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"Task is already running"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := api.NewClient(srv.URL)
	task, err := cl.TkResumeAgentTask(context.Background(), "ok-1")
	if err != nil {
		t.Fatalf("ok resume failed: %v", err)
	}
	if task == nil || task.ID != "new-1" || task.Status != "running" {
		t.Fatalf("unexpected decoded task: %+v", task)
	}

	_, err = cl.TkResumeAgentTask(context.Background(), "busy-1")
	var ae *api.Error
	if !errors.As(err, &ae) || ae.Status != http.StatusConflict || ae.Message != "Task is already running" {
		t.Fatalf("expected 409 api.Error, got %v", err)
	}
}
