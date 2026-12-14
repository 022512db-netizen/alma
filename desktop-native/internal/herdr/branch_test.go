package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBranchableAgent(t *testing.T) {
	for _, a := range []string{"claude", "codex", "pi", "omp"} {
		if !BranchableAgent(a) {
			t.Fatalf("BranchableAgent(%q) = false, want true", a)
		}
	}
	for _, a := range []string{"agy", "gemini", "opencode", "grok", ""} {
		if BranchableAgent(a) {
			t.Fatalf("BranchableAgent(%q) = true, want false", a)
		}
	}
}

func TestChatBackendBranch(t *testing.T) {
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/herdr/branch" || r.Method != http.MethodPost {
			t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		switch gotBody["message_id"] {
		case "err-agent":
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "unsupported_agent", "message": "agy can't be branched"}})
		case "old":
			w.WriteHeader(http.StatusNotFound)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "pane_id": "w1:p9", "session_id": "s-new", "text": "hello"})
		}
	}))
	defer srv.Close()
	b := &ChatBackend{Base: srv.URL, HTTP: srv.Client()}

	res, err := b.Branch(context.Background(), "w1:p1", "a1", "after")
	if err != nil {
		t.Fatal(err)
	}
	if res.PaneID != "w1:p9" || res.SessionID != "s-new" || res.Text != "hello" {
		t.Fatalf("res = %+v", res)
	}
	if gotBody["pane_id"] != "w1:p1" || gotBody["message_id"] != "a1" || gotBody["mode"] != "after" {
		t.Fatalf("body = %v", gotBody)
	}

	if _, err := b.Branch(context.Background(), "w1:p1", "err-agent", "after"); err == nil {
		t.Fatal("want error for unsupported_agent")
	}
	if _, err := b.Branch(context.Background(), "w1:p1", "old", "after"); err != ErrBranchOld {
		t.Fatalf("want ErrBranchOld, got %v", err)
	}
}
