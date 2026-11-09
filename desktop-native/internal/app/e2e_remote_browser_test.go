//go:build e2e

package app

// Remote Browser, first cut: a link opened on another computer, and that
// computer's Remote Screen showing the browser window alone.

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestE2ERemoteBrowserOpen(t *testing.T) {
	f := hdtLoadFixtures(t)
	var (
		mu      sync.Mutex
		opened  []string
		windows []string
		release = make(chan struct{})
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/herdr/open-url", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			URL string `json:"url"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		opened = append(opened, body.URL)
		mu.Unlock()
		<-release // the browser takes a moment to come forward
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "window": map[string]any{"id": 4242, "app": "Google Chrome", "title": "Remote Browser — Artifact"}})
	})
	mux.HandleFunc("/ws/screen", func(w http.ResponseWriter, r *http.Request) {
		win := r.URL.Query().Get("window")
		mu.Lock()
		windows = append(windows, win)
		mu.Unlock()
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		status := map[string]any{"type": "status", "bound": true, "width": 1440, "height": 900}
		if win == "4242" {
			status = map[string]any{"type": "status", "bound": true, "width": 1100, "height": 760,
				"window": map[string]any{"id": 4242, "app": "Google Chrome", "title": "Remote Browser — Artifact"}}
		}
		for _, m := range []map[string]any{status, {"type": "frame", "data": base64.StdEncoding.EncodeToString(f.desk)}} {
			b, _ := json.Marshal(m)
			_ = c.Write(r.Context(), websocket.MessageText, b)
		}
		for {
			if _, _, err := c.Read(r.Context()); err != nil {
				return
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	var once sync.Once
	open := func() { once.Do(func() { close(release) }) }
	t.Cleanup(open) // before srv.Close: a failed test leaves no handler waiting

	b := &herdr.Backend{HostID: "mini", Base: srv.URL}
	pane := &hdtPane{HostID: "mini", HostName: "Studio Mac", Remote: true, Backend: b}
	shown := false // the page appears with the click, as navigating there does
	a, p, tt := hdtE2E(t, 1014, 781, func(a *App, c *ui.Context, pal *theme.Palette) {
		if !shown {
			return
		}
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtRemoteScreen(c, pal, pane, func() {}) })
	})
	a.hdtStartRemoteOpen("mini", "Studio Mac", b, "https://claude.ai/artifact/5cSem39UQ1RgUmtimnwRcB", nil)
	shown = true
	tt.Frame()
	hdtSettle(p, tt, 300*time.Millisecond)
	if !tt.HasText("Opening on Studio Mac…") || !tt.HasText("claude.ai") {
		t.Fatalf("while opening: %q", tt.Texts())
	}
	shot(t, tt, "remote-browser-opening")
	mu.Lock()
	if len(windows) != 0 {
		t.Fatalf("the screen connected before the window was known: %v", windows)
	}
	mu.Unlock()

	open()
	p.until(t, "the window", 10*time.Second, tt, func() bool {
		st := a.hdt().remotes["mini"]
		return st != nil && st.img != nil && st.live.State().Window != nil
	})
	hdtSettle(p, tt, 300*time.Millisecond)
	mu.Lock()
	if len(opened) != 1 || opened[0] != "https://claude.ai/artifact/5cSem39UQ1RgUmtimnwRcB" {
		t.Fatalf("opened %v", opened)
	}
	if len(windows) != 1 || windows[0] != "4242" {
		t.Fatalf("screen sockets %v, want one for window 4242", windows)
	}
	mu.Unlock()
	if !tt.HasText("Remote Browser — Artifact") {
		t.Fatalf("header: %q", tt.Texts())
	}
	shot(t, tt, "remote-browser-window")

	// The way out: the whole screen, on a socket of its own.
	if err := tt.Click("Show the whole screen"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the whole screen", 10*time.Second, tt, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(windows) == 2 && windows[1] == ""
	})
	hdtSettle(p, tt, 300*time.Millisecond)
	if !tt.HasText("Remote Screen") {
		t.Fatalf("header after: %q", tt.Texts())
	}
}
