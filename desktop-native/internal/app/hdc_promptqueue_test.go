package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func testQueuedPermissionScreen(queue, detail, cmd string) string {
	title := " Bash command · from the general-purpose agent"
	if queue != "" {
		pad := max(1, 71-len([]rune(title))-len([]rune(queue)))
		title += strings.Repeat(" ", pad) + queue
	}
	return strings.Join([]string{
		"✻ Waiting for 5 background agents to finish",
		"",
		strings.Repeat("─", 71),
		title,
		" " + detail,
		strings.Repeat("╌", 71),
		" │ " + cmd,
		strings.Repeat("╌", 71),
		" This shell -c script runs rm and could not be checked",
		"",
		" Do you want to proceed?",
		" ❯ 1. Yes",
		"   2. No",
		"",
		" Esc to cancel · Tab to amend · ctrl+x ctrl+k twice to stop backgroun…",
	}, "\n")
}

// TestHdcPromptQueueConsecutiveClicks verifies that answering a queued
// permission prompt ("Do you want to proceed?" Yes/No) immediately unlocks the
// next queued prompt without waiting for any timeout or being dropped by a
// stale pr.chosen, including when two queued prompts run the exact same command
// or when the queue total grows mid-flight.
func TestHdcPromptQueueConsecutiveClicks(t *testing.T) {
	prefix := "cd ~/dev/wt/magpie-provlink-break && "
	screens := []string{
		testQueuedPermissionScreen("1 of 4", "Task 1", prefix+"rm -rf /tmp/q1"),
		testQueuedPermissionScreen("2 of 4", "Task 2", prefix+"rm -rf /tmp/q2"),
		testQueuedPermissionScreen("3 of 5", "Task 3", prefix+"rm -rf /tmp/shared"),
		testQueuedPermissionScreen("4 of 5", "Task 4", prefix+"rm -rf /tmp/shared"),
		"✻ Waiting for 5 background agents to finish\n\n❯ ",
	}
	var mu sync.Mutex
	stage := 0
	var sends [][]string
	growOnSecondConfirm := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
			Params struct {
				Keys []string `json:"keys"`
			} `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("content-type", "application/json")
		switch req.Method {
		case "pane.read":
			mu.Lock()
			s := screens[stage]
			// Simulate a 5th background agent entering the queue while user
			// clicks Yes on "2 of 4" (confirm reads "2 of 5").
			if stage == 1 && growOnSecondConfirm {
				s = testQueuedPermissionScreen("2 of 5", "Task 2", prefix+"rm -rf /tmp/q2")
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"read": map[string]any{"text": s}}})
		case "pane.send_keys":
			mu.Lock()
			sends = append(sends, append([]string(nil), req.Params.Keys...))
			if stage < len(screens)-1 {
				stage++
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"ok": true}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"ok": true}})
		}
	}))
	t.Cleanup(srv.Close)

	var uiMu sync.Mutex
	a := New()
	t.Cleanup(a.Close)
	a.post = func(fn func()) {
		uiMu.Lock()
		defer uiMu.Unlock()
		fn()
	}
	b := herdr.NewChatBackend("local", srv.URL)
	ps := &hdcPaneSt{
		sel: &hdcSel{
			HostID:  "local",
			Backend: b,
			Pane:    herdr.ChatPane{ID: "p2", Agent: "claude", AgentStatus: "blocked"},
		},
		prompt: hdcPromptSt{gen: 1, mounted: true},
	}

	// Seed prompt 1 off screen.
	ps.prompt.screen = screens[0]
	ps.prompt.prompt = ps.readPrompt(screens[0])
	if ps.prompt.prompt == nil || ps.prompt.prompt.QueuePos() != 1 {
		t.Fatalf("initial prompt = %+v", ps.prompt.prompt)
	}

	waitFor := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			uiMu.Lock()
			ok := cond()
			uiMu.Unlock()
			if ok {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	for wantPos := 1; wantPos <= 4; wantPos++ {
		if wantPos == 2 {
			mu.Lock()
			growOnSecondConfirm = true
			mu.Unlock()
		}
		uiMu.Lock()
		cur := ps.prompt.prompt
		if cur == nil || cur.QueuePos() != wantPos {
			uiMu.Unlock()
			t.Fatalf("step %d: prompt = %+v", wantPos, cur)
		}
		a.hdcPromptChoose(ps, 0, cur, func() {})
		// Duplicate rapid click on the exact same ask must be ignored.
		a.hdcPromptChoose(ps, 0, cur, func() {})
		uiMu.Unlock()

		wantNext := wantPos + 1
		waitFor("prompt advance", func() bool {
			if wantPos == 4 {
				return ps.prompt.prompt == nil
			}
			return ps.prompt.prompt != nil && ps.prompt.prompt.QueuePos() == wantNext && ps.prompt.chosen == ""
		})
	}

	mu.Lock()
	gotSends := len(sends)
	mu.Unlock()
	if gotSends != 4 {
		t.Fatalf("sent %d key presses (%v), want 4", gotSends, sends)
	}
	for i, keys := range sends {
		if strings.Join(keys, ",") != "enter" {
			t.Fatalf("send %d = %v, want [enter]", i, keys)
		}
	}
	uiMu.Lock()
	var toasts []string
	for _, it := range a.toasts {
		toasts = append(toasts, it.title)
	}
	uiMu.Unlock()
	if len(toasts) > 0 {
		t.Fatalf("unexpected toasts %q", toasts)
	}
}

// TestHdcPromptQueueDroppedKeyUnlocksRetry verifies that if a sent Enter is
// ignored (e.g. Claude Code input grace window) and the exact same queued
// prompt remains on screen, the guard releases once re-reads finish so a retry
// click submits cleanly.
func TestHdcPromptQueueDroppedKeyUnlocksRetry(t *testing.T) {
	s1 := testQueuedPermissionScreen("5 of 16", "Task 5", "cd ~/wt && rm -rf /tmp/q5")
	s2 := testQueuedPermissionScreen("6 of 16", "Task 6", "cd ~/wt && rm -rf /tmp/q6")
	var mu sync.Mutex
	attempts := 0
	curScreen := s1

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("content-type", "application/json")
		switch req.Method {
		case "pane.read":
			mu.Lock()
			s := curScreen
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"read": map[string]any{"text": s}}})
		case "pane.send_keys":
			mu.Lock()
			attempts++
			if attempts >= 2 {
				curScreen = s2
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"ok": true}})
		}
	}))
	t.Cleanup(srv.Close)

	var uiMu sync.Mutex
	a := New()
	t.Cleanup(a.Close)
	a.post = func(fn func()) {
		uiMu.Lock()
		defer uiMu.Unlock()
		fn()
	}
	ps := &hdcPaneSt{
		sel: &hdcSel{
			HostID:  "local",
			Backend: herdr.NewChatBackend("local", srv.URL),
			Pane:    herdr.ChatPane{ID: "p2", Agent: "claude", AgentStatus: "blocked"},
		},
		prompt: hdcPromptSt{gen: 1, mounted: true},
	}
	ps.prompt.screen = s1
	ps.prompt.prompt = ps.readPrompt(s1)

	uiMu.Lock()
	a.hdcPromptChoose(ps, 0, ps.prompt.prompt, func() {})
	uiMu.Unlock()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		uiMu.Lock()
		unlocked := ps.prompt.chosen == "" && ps.prompt.answering.seq == 0
		uiMu.Unlock()
		if unlocked {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	uiMu.Lock()
	if ps.prompt.chosen != "" || ps.prompt.answering.seq != 0 {
		uiMu.Unlock()
		t.Fatalf("guard stayed locked after dropped key: chosen=%q seq=%d", ps.prompt.chosen, ps.prompt.answering.seq)
	}
	a.hdcPromptChoose(ps, 0, ps.prompt.prompt, func() {})
	uiMu.Unlock()

	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		uiMu.Lock()
		advanced := ps.prompt.prompt != nil && ps.prompt.prompt.QueuePos() == 6 && ps.prompt.chosen == ""
		uiMu.Unlock()
		if advanced {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("retry click after dropped key did not advance to 6 of 16")
}
