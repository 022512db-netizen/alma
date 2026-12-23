//go:build e2e

package app

// /new typed in the chat: Claude Code starts another session (it records
// the command as /clear), and what is said after it shows in the chat
// below it, with no "/new · Shown on the terminal" standing in for the
// command at the bottom (X: Suxinnai_). A command that moves the pane to
// another session (/resume) leaves no echo in the new one either.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestE2EHdcNewSession(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	fx := hdcLoadFixture(t)
	var mu sync.Mutex
	session := "s-old"
	items := map[string][]map[string]any{
		"s-old": {
			{"id": "u1", "kind": "user", "text": "Add a test for the reset broadcast.", "time": "2026-11-02T09:00:00Z"},
			{"id": "a1", "kind": "assistant", "text": "Added the test. All 14 tests pass.", "time": "2026-11-02T09:01:00Z"},
		},
	}
	var prompts []string
	var p *pump
	var sel *hdcSel
	page := func() map[string]any {
		list := items[session]
		return map[string]any{
			"session_id": session,
			"page":       map[string]any{"start": 0, "end": len(list) * 100, "items": list},
			"queued":     []any{},
			"settings":   map[string]any{"model": "claude-opus-5-5", "cwd": "/Users/me/alma"},
			"home":       "/Users/me",
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/herdr/chat", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(page())
	})
	mux.HandleFunc("/api/herdr/commands", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(fx.Commands)
	})
	mux.HandleFunc("/api/herdr/rpc", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		if req.Method == "pane.read" {
			json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"read": map[string]any{"text": "\n❯ "}}})
			return
		}
		if req.Method == "agent.prompt" {
			text, _ := req.Params["text"].(string)
			mu.Lock()
			prompts = append(prompts, text)
			mu.Unlock()
			// As Claude Code does: /new is /clear, a new session file
			// opening with the command; a message gets its answer.
			go func() {
				time.Sleep(700 * time.Millisecond)
				mu.Lock()
				now := time.Now().UTC().Format(time.RFC3339)
				switch strings.TrimSpace(text) {
				case "/new":
					session = "s-new"
					items[session] = []map[string]any{{"id": "c1", "kind": "notice", "text": "/clear", "command": "input", "time": now}}
					mu.Unlock()
					p.post(func() { sel.Pane.SessionID = "s-new" })
					return
				case "/resume":
					// The picker, then an older session: nothing about the command in it.
					session = "s-old"
					mu.Unlock()
					p.post(func() { sel.Pane.SessionID = "s-old" })
					return
				}
				n := strconv.Itoa(len(items[session]))
				items[session] = append(items[session],
					map[string]any{"id": "u" + n, "kind": "user", "text": text, "time": now},
					map[string]any{"id": "a" + n, "kind": "assistant", "text": strings.Repeat("A long answer line.\n\n", 30) + "pong " + n, "time": now})
				mu.Unlock()
			}()
		}
		json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{}})
	})
	mux.HandleFunc("/ws/herdr/chat", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		mu.Lock()
		followed, sent := session, len(items[session])
		mu.Unlock()
		for ctx.Err() == nil {
			time.Sleep(200 * time.Millisecond)
			mu.Lock()
			now, list := session, items[session]
			mu.Unlock()
			if now != followed {
				b, _ := json.Marshal(map[string]any{"type": "session_changed", "session_id": now})
				c.Write(ctx, websocket.MessageText, b)
				c.Close(websocket.StatusNormalClosure, "")
				return
			}
			if len(list) > sent {
				b, _ := json.Marshal(map[string]any{"type": "items", "items": list[sent:], "end": len(list) * 100})
				sent = len(list)
				if c.Write(ctx, websocket.MessageText, b) != nil {
					return
				}
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	b := herdr.NewChatBackend("local", srv.URL)
	hdcTestSelect = func(a *App) *hdcSel {
		if sel == nil {
			cp := fx.pane("p2")
			cp.SessionID = "s-old"
			sel = &hdcSel{HostID: "local", HostName: "This Mac", Backend: b, Pane: cp}
		}
		return sel
	}
	t.Cleanup(func() { hdcTestSelect = nil })
	p = &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	view := func(c *ui.Context) {
		pl := a.palette(c)
		cgDocRoot(ui.Box(c).Fill().Background(pl.Background)).Children(func() {
			ui.Column(c.Key("hdc-e2e-main")).Fill().Padding(39, 0, 0, 266).Children(func() {
				a.hdcPane(c, pl)
			})
		})
	}
	tt := ui.NewTester(view, 1280, 820)
	tt.SetScale(2)
	t.Cleanup(a.Close)
	e := &hdcE2E{a: a, tt: tt, p: p, cur: "p2"}
	e.until(t, "the old session", func() bool { return tt.HasText("Added the test. All 14 tests pass.") })

	send := func(text string) {
		t.Helper()
		mu.Lock()
		n := len(prompts)
		mu.Unlock()
		r := e.find(t, "Attach files") // the textarea is above the toolbar
		tt.ClickAt(r.X+200, r.Y-25)
		e.idle(200 * time.Millisecond)
		tt.Type(text)
		e.idle(300 * time.Millisecond)
		// The "/" list may take the first Enter.
		for i := 0; i < 3; i++ {
			tt.Key(0, ui.KeyEnter)
			e.idle(500 * time.Millisecond)
			mu.Lock()
			done := len(prompts) > n
			mu.Unlock()
			if done {
				return
			}
		}
		t.Fatalf("%q was not sent; texts: %s", text, strings.Join(tt.Texts(), " | "))
	}
	send("/new")
	e.until(t, "the new session", func() bool { return !tt.HasText("Added the test. All 14 tests pass.") })
	// Past the time a command has to show up in the transcript.
	e.idle(hdcEchoAfter + time.Second)
	time.Sleep(hdcEchoAfter)
	e.idle(time.Second)
	t.Log("after /new:", strings.Join(tt.Texts(), " | "))
	shot(t, tt, "newsession-after-new")
	send("hello after new")
	e.until(t, "the reply in the new session", func() bool { return tt.HasText("hello after new") && tt.HasText("pong 1") })
	t.Log("after a message:", strings.Join(tt.Texts(), " | "))
	shot(t, tt, "newsession-after-message")
	// The chat fitted the window until this reply grew past it, line by
	// line: the view goes along to its end.
	if r, ok := tt.Find("pong 1"); !ok || r.Y < 0 || r.Y > 820 {
		t.Fatalf("the first long reply's end is out of sight: %+v %v", r, ok)
	}
	send("second message")
	e.until(t, "the second reply", func() bool { return tt.HasText("pong 3") })
	e.idle(2 * time.Second)
	shot(t, tt, "newsession-after-second")
	if r, ok := tt.Find("pong 3"); !ok || r.Y < 0 || r.Y > 820 {
		t.Fatalf("the latest reply is out of sight: %+v %v", r, ok)
	}
	if n := len(tt.FindAll("/new")); n > 0 {
		t.Fatalf("/new still shows as a command Claude kept out of its transcript (%d); it records it as /clear: %s", n, strings.Join(tt.Texts(), " | "))
	}

	send("/resume")
	e.until(t, "the resumed session", func() bool { return tt.HasText("Added the test. All 14 tests pass.") })
	time.Sleep(hdcEchoAfter + 500*time.Millisecond)
	e.idle(time.Second)
	if n := len(tt.FindAll("/resume")); n > 0 {
		t.Fatalf("/resume, sent in the session left, shows in the resumed one: %s", strings.Join(tt.Texts(), " | "))
	}
}
