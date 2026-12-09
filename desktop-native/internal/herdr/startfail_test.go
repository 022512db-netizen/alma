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

// TestNewAgentTabSaysWhenTheAgentDidNotStart: an agent.start the host
// refuses reaches SetOnStartFailed, and nothing is typed into the shell
// (Discord: brodyliu68 — the desktop left a bare shell and said nothing).
func TestNewAgentTabSaysWhenTheAgentDidNotStart(t *testing.T) {
	for _, tc := range []struct {
		name, startErr string
		typed          bool
	}{
		{"not installed", "claude isn't installed there: zsh: command not found: claude", false},
		{"never came up", "claude didn't start: brodyliu@mini ~ %", false},
		{"shell asks", `pane p1 is not an available shell: the shell asks "Would you like to update? [Y/n]"`, false},
		{"old herdr", "invalid request: unknown variant `agent.start`", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var methods []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Method string `json:"method"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				mu.Lock()
				methods = append(methods, body.Method)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				switch body.Method {
				case "tab.create":
					_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"root_pane": map[string]any{"pane_id": "p1"}}})
				case "agent.start":
					_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": tc.startErr}})
				default:
					_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{}})
				}
			}))
			defer srv.Close()
			got := make(chan string, 1)
			SetOnStartFailed(func(agent AgentKind, paneID string, err error) {
				got <- string(agent) + "|" + paneID + "|" + err.Error()
			})
			defer SetOnStartFailed(nil)
			old := startRetryFor
			startRetryFor = time.Millisecond
			defer func() { startRetryFor = old }()

			s := NewStore(BackendFor(LocalHostID, srv.URL, ""))
			id, err := s.NewAgentTab(context.Background(), Workspace{ID: "w1"}, "", "claude", false)
			if err != nil || id != "p1" {
				t.Fatalf("NewAgentTab = %q, %v", id, err)
			}
			if tc.typed {
				deadline := time.Now().Add(3 * time.Second)
				for time.Now().Before(deadline) {
					mu.Lock()
					n := len(methods)
					last := ""
					if n > 0 {
						last = methods[n-1]
					}
					mu.Unlock()
					if last == "pane.send_keys" {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				select {
				case m := <-got:
					t.Fatalf("an older herdr gets the command typed, not a failure: %s", m)
				default:
				}
				mu.Lock()
				defer mu.Unlock()
				if methods[len(methods)-1] != "pane.send_keys" {
					t.Fatalf("methods = %v, want the command typed", methods)
				}
				return
			}
			select {
			case m := <-got:
				if want := "claude|p1|" + tc.startErr; m != want {
					t.Fatalf("heard %q, want %q", m, want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the failure was never heard")
			}
			time.Sleep(50 * time.Millisecond)
			mu.Lock()
			defer mu.Unlock()
			for _, m := range methods {
				if m == "pane.send_text" || m == "pane.send_keys" {
					t.Fatalf("typed into the shell after a failure: %v", methods)
				}
			}
		})
	}
}
