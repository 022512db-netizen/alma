package herdr

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestExtractTodosFromItemsAndSignature(t *testing.T) {
	items := []ChatItem{
		{ID: "1", Kind: KindTool, Tool: &ToolCall{ID: "c1", Name: "TodoWrite", Done: true, Input: map[string]any{
			"todos": []any{
				map[string]any{"content": "Step 1", "status": "completed"},
				map[string]any{"content": "Step 2", "status": "in_progress", "activeForm": "Doing step 2"},
			},
		}}},
		// In-flight empty todo call must not clear prior list.
		{ID: "2", Kind: KindTool, Tool: &ToolCall{ID: "c2", Name: "TodoWrite", Done: false, Input: map[string]any{"todos": []any{}}}},
		// Errored todo call must be ignored.
		{ID: "3", Kind: KindTool, Tool: &ToolCall{ID: "c3", Name: "TodoWrite", Done: true, IsError: true, Input: map[string]any{"todos": []any{}}}},
	}
	got, ok := ExtractTodosFromItems(items)
	if !ok {
		t.Fatal("expected todos")
	}
	want := []TodoItem{
		{Content: "Step 1", Status: "completed"},
		{Content: "Step 2", Status: "in_progress", ActiveForm: "Doing step 2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}

	// Codex update_plan and Agy update_steps.
	codex, ok := ExtractTodosFromItems([]ChatItem{
		{ID: "u1", Kind: KindTool, Tool: &ToolCall{ID: "f1", Name: "update_plan", Done: true, Input: map[string]any{
			"plan": []any{map[string]any{"step": "Audit", "status": "completed"}, map[string]any{"step": "Fix", "status": "in_progress"}},
		}}},
	})
	if !ok || len(codex) != 2 || codex[0].Content != "Audit" || codex[1].Status != "in_progress" {
		t.Fatalf("codex: %#v, %v", codex, ok)
	}
	agy, ok := ExtractTodosFromItems([]ChatItem{
		{ID: "a1", Kind: KindTool, Tool: &ToolCall{ID: "s1", Name: "update_steps", Done: true, Input: map[string]any{
			"steps": []any{map[string]any{"title": "Draft", "status": "done"}, map[string]any{"title": "Ship", "status": "pending"}},
		}}},
	})
	if !ok || len(agy) != 2 || agy[0].Status != "completed" || agy[1].Content != "Ship" {
		t.Fatalf("agy: %#v, %v", agy, ok)
	}

	// Signature distinguishes status changes.
	s1 := TodosSignature(want)
	want[1].Status = "completed"
	s2 := TodosSignature(want)
	if s1 == "" || s1 == s2 {
		t.Fatalf("expected distinct signatures, got %q vs %q", s1, s2)
	}
}

func TestChatStoreTodosHTTPAndLiveWS(t *testing.T) {
	wsDone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/herdr/chat" {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"type":"tick","end":100}`))
			_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"type":"todos","todos":[{"content":"Task 1","status":"completed"},{"content":"Task 2","status":"in_progress"}]}`))
			<-wsDone
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"session_id":"s1","page":{"start":50,"end":100,"items":[{"id":"m1","kind":"assistant","text":"working"}]},"todos":[{"content":"Task 1","status":"in_progress"},{"content":"Task 2","status":"pending"}]}`)
	}))
	defer srv.Close()

	s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
	s.loadLatest(context.Background())
	got := s.State().Todos
	if len(got) != 2 || got[0].Status != "in_progress" || got[1].Content != "Task 2" {
		t.Fatalf("HTTP todos = %#v", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	updated := make(chan []TodoItem, 4)
	s.OnChange = func() {
		td := s.State().Todos
		if len(td) == 2 && td[0].Status == "completed" {
			select {
			case updated <- td:
			default:
			}
		}
	}
	go func() {
		_ = s.follow(ctx)
	}()

	select {
	case td := <-updated:
		if td[1].Status != "in_progress" {
			t.Fatalf("WS todos = %#v", td)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for WS todos update")
	}
	close(wsDone)
	cancel()
}

func TestChatStoreTodosFallbackForOlderServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"session_id":"s1","page":{"start":0,"end":100,"items":[{"id":"t1","kind":"tool","tool":{"id":"c1","name":"TodoWrite","done":true,"input":{"todos":[{"content":"Legacy","status":"in_progress"}]}}}]}}`)
	}))
	defer srv.Close()

	s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
	s.loadLatest(context.Background())
	got := s.State().Todos
	if len(got) != 1 || got[0].Content != "Legacy" || got[0].Status != "in_progress" {
		t.Fatalf("fallback todos = %#v", got)
	}
}
