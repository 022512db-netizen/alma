package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// settleHost is a fake computer whose herdr holds the agent as still
// starting for the first `starting` asks (-1: always).
func settleHost(t *testing.T, starting int, code, msg string) (*ChatBackend, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	asks := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		calls = append(calls, body.Method)
		hold := false
		if body.Method == "agent.prompt" {
			asks++
			hold = starting < 0 || asks <= starting
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if hold {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": msg}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{}})
	}))
	t.Cleanup(srv.Close)
	return NewChatBackend("h1", srv.URL), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), calls...)
	}
}

func shortComposerSettle(t *testing.T, settle time.Duration) {
	t.Helper()
	s, r := composerSettle, composerRetry
	composerSettle, composerRetry = settle, 5*time.Millisecond
	t.Cleanup(func() { composerSettle, composerRetry = s, r })
}

// A new Codex chat whose agent herdr still holds as starting takes the
// message from the box once it is ready (yetone/alma-releases#952).
func TestPromptWaitsOutStartingAgent(t *testing.T) {
	shortComposerSettle(t, 5*time.Second)
	b, calls := settleHost(t, 3, "agent_not_ready", "codex-1 is not ready")
	if err := b.Prompt(context.Background(), "p1", "hi"); err != nil {
		t.Fatal(err)
	}
	got := calls()
	if len(got) != 4 {
		t.Fatalf("calls %v, want four agent.prompt", got)
	}
	for _, m := range got {
		if m != "agent.prompt" {
			t.Fatalf("calls %v: pasted to an agent that became ready", got)
		}
	}
}

// One that never settles (on Windows Codex's output keeps coming) gets
// the text pasted, as a new tab's first prompt does, instead of the box
// giving up.
func TestPromptPastesToAgentThatNeverSettles(t *testing.T) {
	shortComposerSettle(t, 60*time.Millisecond)
	b, calls := settleHost(t, -1, "unavailable", "codex-1 is still starting: its output has not settled")
	if err := b.Prompt(context.Background(), "p1", "hi"); err != nil {
		t.Fatal(err)
	}
	got := calls()
	if n := len(got); n < 3 || got[n-2] != "pane.send_text" || got[n-1] != "pane.send_keys" {
		t.Fatalf("calls %v, want asks then a paste and Enter", got)
	}
}

// Any other refusal still comes back at once.
func TestPromptOtherErrorsReturn(t *testing.T) {
	shortComposerSettle(t, 5*time.Second)
	b, calls := settleHost(t, -1, "agent_blocked", "The agent is waiting on a choice")
	if err := b.Prompt(context.Background(), "p1", "hi"); !AgentBlocked(err) {
		t.Fatalf("err %v, want agent_blocked", err)
	}
	if got := calls(); len(got) != 1 {
		t.Fatalf("calls %v, want one", got)
	}
}
