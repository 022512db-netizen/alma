package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Sending a message or slash command in Herdr Chat must never automatically
// open the right sidebar Terminal beside the chat (showing GUI + TUI together).
func TestHdcSendNeverAutoOpensTerminal(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	var mu sync.Mutex
	var prompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/rpc"):
			var body struct {
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Method == "agent.prompt" {
				if text, _ := body.Params["text"].(string); text != "" {
					mu.Lock()
					prompts = append(prompts, text)
					mu.Unlock()
				}
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		case strings.HasSuffix(r.URL.Path, "/commands"):
			_, _ = w.Write([]byte(`{"commands":[]}`))
		case strings.HasSuffix(r.URL.Path, "/models"):
			_, _ = w.Write([]byte(`{"models":[],"efforts":[]}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	a := New()
	defer a.Close()
	ch := make(chan func(), 64)
	a.post = func(fn func()) { ch <- fn }
	a.current, a.cv.page = "", "/agents"
	dock := &artState{hd: true, tab: artTabFiles, open: false}
	artStatesMu.Lock()
	artHdStates[a] = dock
	artStatesMu.Unlock()
	t.Cleanup(func() { artStatesMu.Lock(); delete(artHdStates, a); artStatesMu.Unlock() })

	cases := []struct {
		agent string
		msg   string
	}{
		{"codex", "/status"},
		{"codex", "/compact"},
		{"codex", "hello"},
		{"pi", "/tree"},
		{"omp", "/model"},
		{"agy", "/model gemini-4-neon-high"},
		{"agy", "/effort high"},
		{"opencode", "/status"},
		{"grok", "/model"},
		{"claude", "/status"},
	}
	p := theme.Light()
	for i, tc := range cases {
		pane := herdr.ChatPane{ID: "p1", Agent: tc.agent, SessionAgent: tc.agent, SessionKind: "id", Cwd: "/w", AgentStatus: "idle"}
		sel := &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", srv.URL), Pane: pane}
		hdcTestSelect = func(*App) *hdcSel { return sel }
		s := &hdcState{store: herdr.NewChatStore(sel.Backend, pane.ID), panes: map[string]*hdcPaneSt{}, drafts: map[string]*hdcDraft{}}
		ps := &hdcPaneSt{key: "local:p1", sel: sel, focusComposer: true}
		d := s.draft(ps.key)
		d.text = tc.msg
		tt := ui.NewTester(func(c *ui.Context) {
			a.hdcComposer(c, p, s, ps, herdr.ChatState{})
		}, 640, 200)
		tt.Frame()
		tt.Frame()
		// Close the slash picker if it opened for a command so Enter submits.
		d.closed, d.closedAt = true, d.text
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()

		deadline := time.Now().Add(3 * time.Second)
		for ps.sent == 0 && time.Now().Before(deadline) {
			select {
			case fn := <-ch:
				fn()
			case <-time.After(10 * time.Millisecond):
			}
		}
		if ps.sent != 1 {
			t.Fatalf("case %d (%s %q): sent=%d, want 1", i, tc.agent, tc.msg, ps.sent)
		}
		if ps.mode == "screen" {
			t.Errorf("case %d (%s %q): ps.mode switched to screen", i, tc.agent, tc.msg)
		}
		if dock.open {
			t.Errorf("case %d (%s %q): right sidebar dock auto-opened (tab=%q)", i, tc.agent, tc.msg, dock.tab)
		}
	}
	hdcTestSelect = nil
	mu.Lock()
	gotPrompts := len(prompts)
	mu.Unlock()
	if gotPrompts != len(cases) {
		t.Fatalf("received %d prompts, want %d", gotPrompts, len(cases))
	}
}

// Switching Codex's model from the composer picker must not pop open the
// sidebar terminal when Codex does not print a confirmation notice.
func TestHdcCodexSwitchNeverAutoOpensTerminal(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/screen"):
			_, _ = w.Write([]byte(`{"text":">_ OpenAI Codex\n"}`))
		case strings.HasSuffix(r.URL.Path, "/rpc"):
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	a := New()
	defer a.Close()
	ch := make(chan func(), 64)
	a.post = func(fn func()) { ch <- fn }
	a.current, a.cv.page = "", "/agents"
	dock := &artState{hd: true, tab: artTabFiles, open: false}
	artStatesMu.Lock()
	artHdStates[a] = dock
	artStatesMu.Unlock()
	t.Cleanup(func() { artStatesMu.Lock(); delete(artHdStates, a); artStatesMu.Unlock() })

	pane := herdr.ChatPane{ID: "p1", Agent: "codex", SessionAgent: "codex", SessionKind: "id", Cwd: "/w", AgentStatus: "idle"}
	sel := &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", srv.URL), Pane: pane}
	hdcTestSelect = func(*App) *hdcSel { return sel }
	t.Cleanup(func() { hdcTestSelect = nil })
	ps := &hdcPaneSt{key: "local:p1", sel: sel}

	switchTo := a.hdcCodexSwitch(ps, herdr.AgentLaunch{})
	switchTo("gpt-6.2-sol", "high")

	deadline := time.Now().Add(5 * time.Second)
	updates := 0
	for updates < 3 && time.Now().Before(deadline) {
		select {
		case fn := <-ch:
			fn()
			updates++
		case <-time.After(20 * time.Millisecond):
		}
	}
	if updates < 3 {
		t.Fatalf("expected codex switch lifecycle updates, got %d", updates)
	}
	if ps.mode == "screen" {
		t.Fatalf("codex switch flipped ps.mode to screen")
	}
	if dock.open {
		t.Fatalf("codex switch auto-opened dock (tab=%q)", dock.tab)
	}
}

// Handing over from a new lazy Herdr chat after sending its first message
// must not slide open the right sidebar Terminal even if the dock or workspace
// previously remembered the Terminal tab.
func TestArtHdGuardNewChatPreventsAutoTerminal(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/workspaces/resolve-path" {
			var body struct {
				Path string `json:"path"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := "ws-term"
			if strings.HasSuffix(body.Path, "files") {
				id = "ws-files"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "path": body.Path})
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	a := New()
	defer a.Close()
	ch := make(chan func(), 64)
	a.post = func(fn func()) { ch <- fn }
	a.client = api.NewClient(srv.URL)
	a.current, a.cv.page = "", "/agents"

	// Case 1: dock is currently open on Terminal when a new chat finishes sending.
	dock := &artState{hd: true, tab: artTabTerminal, open: true}
	artStatesMu.Lock()
	artHdStates[a] = dock
	artStatesMu.Unlock()
	t.Cleanup(func() { artStatesMu.Lock(); delete(artHdStates, a); artStatesMu.Unlock() })

	a.artHdGuardNewChat("hd:local:p1")
	if dock.open {
		t.Fatal("dock left open on Terminal after new chat handover")
	}

	// Case 2: dock was open on Files (e.g. cold start before bind), while the
	// resolved workspace's saved tab was Terminal -> artHdBind closes it instead
	// of flipping to Terminal.
	artSaveTab("ws-term", artTabTerminal)
	dock.open, dock.tab, dock.wsID = true, artTabFiles, ""
	selTerm := &hdcSel{HostID: "local", Pane: herdr.ChatPane{ID: "p2", Cwd: "/repo/term"}}
	hdcTestSelect = func(*App) *hdcSel { return selTerm }
	t.Cleanup(func() { hdcTestSelect = nil })

	owner := artHdOwnerOf(selTerm)
	a.artHdGuardNewChat(owner)
	a.artHdBind(owner)
	deadline := time.Now().Add(3 * time.Second)
	for dock.binding && time.Now().Before(deadline) {
		select {
		case fn := <-ch:
			fn()
		case <-time.After(10 * time.Millisecond):
		}
	}
	if dock.open {
		t.Fatalf("artHdBind left dock open on saved Terminal tab (tab=%q)", dock.tab)
	}

	// Case 3: workspace's saved tab is Files -> stays open on Files.
	artSaveTab("ws-files", artTabFiles)
	dock.open, dock.tab, dock.wsID = true, artTabFiles, ""
	selFiles := &hdcSel{HostID: "local", Pane: herdr.ChatPane{ID: "p3", Cwd: "/repo/files"}}
	hdcTestSelect = func(*App) *hdcSel { return selFiles }

	owner3 := artHdOwnerOf(selFiles)
	a.artHdGuardNewChat(owner3)
	a.artHdBind(owner3)
	deadline = time.Now().Add(3 * time.Second)
	for dock.binding && time.Now().Before(deadline) {
		select {
		case fn := <-ch:
			fn()
		case <-time.After(10 * time.Millisecond):
		}
	}
	if !dock.open || dock.tab != artTabFiles {
		t.Fatalf("dock with saved Files tab: open=%v tab=%q, want true/files", dock.open, dock.tab)
	}
}
