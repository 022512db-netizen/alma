package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestParseSnapshotPermissionModeAndLaunchDefault(t *testing.T) {
	snap := ParseSnapshot(map[string]any{
		"workspaces": []any{map[string]any{"workspace_id": "w1", "label": "app"}},
		"tabs":       []any{map[string]any{"tab_id": "t1", "workspace_id": "w1", "number": float64(1)}},
		"panes": []any{
			map[string]any{"pane_id": "p1", "workspace_id": "w1", "tab_id": "t1", "agent": "claude", "permission_mode": "bypass"},
			map[string]any{"pane_id": "p2", "workspace_id": "w1", "tab_id": "t1", "agent": "codex", "permission_mode": "ask"},
			map[string]any{"pane_id": "p3", "workspace_id": "w1", "tab_id": "t1", "agent": "pi"},
		},
	})
	if got := PanePermissionMode(*snap.FindPane("p1")); got != PermissionModeBypass {
		t.Fatalf("p1 mode = %q, want bypass", got)
	}
	if got := PanePermissionMode(*snap.FindPane("p2")); got != PermissionModeAsk {
		t.Fatalf("p2 mode = %q, want ask", got)
	}
	if got := PanePermissionMode(*snap.FindPane("p3")); got != "" {
		t.Fatalf("p3 mode = %q, want empty", got)
	}
	cp := ChatPaneOf(snap, *snap.FindPane("p1"))
	if !cp.CanSetPermission() || cp.EffectivePermissionMode() != PermissionModeBypass {
		t.Fatalf("ChatPaneOf p1: can=%v mode=%q", cp.CanSetPermission(), cp.EffectivePermissionMode())
	}

	launch := ParseAgentLaunch(map[string]any{
		"models":                []any{map[string]any{"id": "opus"}},
		"defaultPermissionMode": "bypass",
	})
	if launch.DefaultPermissionMode != PermissionModeBypass {
		t.Fatalf("DefaultPermissionMode = %q, want bypass", launch.DefaultPermissionMode)
	}
}

func TestPerPaneLaunchPermOverrideBeatsGlobal(t *testing.T) {
	prev := skipPermissions.Load()
	SetSkipPermissions(true)
	defer SetSkipPermissions(prev)

	var mu sync.Mutex
	var startedArgs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		method, _ := body["method"].(string)
		params, _ := body["params"].(map[string]any)
		w.Header().Set("Content-Type", "application/json")
		switch method {
		case "tab.create":
			_, _ = w.Write([]byte(`{"result":{"pane_id":"hc:t9"}}`))
		case "agent.start":
			mu.Lock()
			if raw, ok := params["args"].([]any); ok {
				for _, x := range raw {
					if s, ok := x.(string); ok {
						startedArgs = append(startedArgs, s)
					}
				}
			}
			mu.Unlock()
			_, _ = w.Write([]byte(`{"result":{"ok":true}}`))
		case "agent.prompt":
			_, _ = w.Write([]byte(`{"result":{"ok":true}}`))
		default:
			_, _ = w.Write([]byte(`{"result":{}}`))
		}
	}))
	defer srv.Close()

	store := NewStore(BackendFor(LocalHostID, srv.URL, ""))
	// Global skipPermissions is ON, but explicit "ask" keeps --dangerously-skip-permissions off.
	_, err := store.NewAgentTabPromptWithPermSteps(context.Background(), Workspace{ID: "w1"}, "", "claude", false, "hello", PermissionModeAsk, nil, "--model", "opus")
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	got := append([]string(nil), startedArgs...)
	mu.Unlock()
	if !slices.Equal(got, []string{"--model", "opus"}) {
		t.Fatalf("explicit ask override args = %v, want [--model opus]", got)
	}
}

func TestStoreSetPermissionModePostsEndpoint(t *testing.T) {
	done := make(chan map[string]string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/herdr/permission-mode" {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			done <- body
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":{"session_id":"s1","permission_mode":"bypass"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	store := NewStore(BackendFor(LocalHostID, srv.URL, ""))
	p := Pane{ID: "hc:t1", Agent: "claude", PermissionMode: PermissionModeAsk}
	store.SetPermissionMode(p, PermissionModeBypass)

	select {
	case body := <-done:
		if body["pane_id"] != "hc:t1" || body["mode"] != "bypass" {
			t.Fatalf("unexpected request body: %v", body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for POST /api/herdr/permission-mode")
	}
}
