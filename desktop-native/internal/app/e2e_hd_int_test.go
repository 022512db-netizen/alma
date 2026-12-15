//go:build e2e

package app

// The three herdr pieces together: the sidebar (H1) at a fake herdr host,
// a row opening the chat pane (H2) inside the real layout, and the pane's
// Terminal tab showing the screen (H3).

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

const hdIntScreen = "\x1b[1;32m❯\x1b[0m pnpm test\r\n\x1b[2m 42 passed\x1b[0m hosts list sorted by last seen\r\n"

// hdIntFake is H1's fake herdr (hdsFixture) with a chat for p3, its screen,
// and p3's session as one the chat can read.
func hdIntFake(t *testing.T) string {
	t.Helper()
	snapshot := func(p4 string) map[string]any {
		s := hdsFixture(p4)
		for _, p := range s["panes"].([]any) {
			pm := p.(map[string]any)
			pm["agent_session"].(map[string]any)["kind"] = "id"
		}
		return s
	}
	js := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	idleWS := func(w http.ResponseWriter, r *http.Request, msgs ...map[string]any) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		for _, m := range msgs {
			b, _ := json.Marshal(m)
			if c.Write(ctx, websocket.MessageText, b) != nil {
				return
			}
		}
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}
	now := time.Now().UTC()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/herdr/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/info"):
			js(w, map[string]any{"online": true})
		case strings.HasSuffix(r.URL.Path, "/mutes"):
			js(w, map[string]any{"workspaces": []any{}, "tabs": []any{}})
		case strings.HasSuffix(r.URL.Path, "/commands"):
			js(w, map[string]any{"commands": []any{}})
		case strings.HasSuffix(r.URL.Path, "/rpc"):
			var body struct {
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch body.Method {
			case "pane.read":
				js(w, map[string]any{"result": map[string]any{"read": map[string]any{"text": hdIntScreen}}})
			case "pane.layout":
				id, _ := body.Params["pane_id"].(string)
				js(w, map[string]any{"result": map[string]any{"layout": map[string]any{"panes": []any{
					map[string]any{"pane_id": id, "rect": map[string]any{"width": 90, "height": 30}}}}}})
			default:
				js(w, map[string]any{"result": map[string]any{}})
			}
		case strings.HasSuffix(r.URL.Path, "/chat"):
			id := r.URL.Query().Get("pane")
			items := []any{
				map[string]any{"id": "u-" + id, "kind": "user", "text": "Can you refactor the hosts list?", "images": []any{}, "queued": false,
					"time": now.Add(-3 * time.Minute).Format(time.RFC3339Nano)},
				map[string]any{"id": "a-" + id, "kind": "assistant", "text": "Done: the hosts list now sorts by last seen (" + id + ").", "images": []any{}, "queued": false,
					"time": now.Add(-2 * time.Minute).Format(time.RFC3339Nano)},
			}
			js(w, map[string]any{"page": map[string]any{"start": 0, "end": len(items), "items": items}})
		default:
			js(w, map[string]any{})
		}
	})
	mux.HandleFunc("/ws/herdr", func(w http.ResponseWriter, r *http.Request) {
		idleWS(w, r, map[string]any{"type": "herdr", "online": true}, map[string]any{"type": "snapshot", "snapshot": snapshot("done")})
	})
	mux.HandleFunc("/ws/herdr/chat", func(w http.ResponseWriter, r *http.Request) { idleWS(w, r) })
	mux.HandleFunc("/ws/herdr/screen", func(w http.ResponseWriter, r *http.Request) {
		idleWS(w, r, map[string]any{"type": "screen", "seq": 1, "cols": 90, "rows": 30, "read": map[string]any{"text": hdIntScreen}})
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String()
}

func TestE2EHdIntegrated(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	fake := hdIntFake(t)

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.hdsConnect(fake)
	a.Connect(base)
	t.Cleanup(a.Close)
	e := &artE2E{a: a, tt: tt, p: p, base: base}
	e.settle(t, "connect", func() bool { return a.connected && a.threadsReady && a.hds.reg != nil })
	e.wait(t, "herdr live", func() bool {
		sel := a.hdsSelected()
		return sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5
	})

	if err := tt.Click("Herdr"); err != nil {
		t.Fatal(err)
	}
	e.idle(800 * time.Millisecond)

	// A sidebar row opens its pane in the main area.
	const title = "Refactor the hosts list"
	r, ok := tt.Find(title)
	if !ok || r.X > 300 {
		t.Fatalf("no sidebar row %q; texts: %s", title, strings.Join(tt.Texts(), " | "))
	}
	tt.ClickAt(r.X+20, r.Y+r.H/2)
	e.wait(t, "p3 selected", func() bool {
		sel := a.hdcSelection()
		return a.cvRoute() == herdr.PaneRoute(herdr.LocalHostID, "p3") && sel != nil && sel.Pane.ID == "p3"
	})
	e.wait(t, "p3's chat", func() bool { return tt.HasText("sorts by last seen (p3)") })
	header := false
	for _, b := range tt.FindAll(title) {
		if b.X > 300 && b.Y < 100 {
			header = true
		}
	}
	if !header {
		t.Errorf("the pane header does not show %q", title)
	}
	away := func() { tt.Move(900, 780) }

	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		a.artSetOpen(false)
		away()
		e.idle(1200 * time.Millisecond)
		e.wait(t, "the chat, the dock closed", func() bool { return tt.HasText("sorts by last seen (p3)") && !a.artS().open })
		shot(t, tt, "hdint-chat-"+scheme)

		// Open the dock's Terminal tab (rightmost "Terminal" button): p3's
		// folder is not on this computer, so the dock has no workspace and
		// the agent is its one session.
		var dockTerm ui.Rect
		foundTerm := false
		for _, r := range tt.FindAll("Terminal") {
			if !foundTerm || r.X > dockTerm.X {
				dockTerm, foundTerm = r, true
			}
		}
		if !foundTerm {
			t.Fatal("Terminal dock button not found")
		}
		tt.ClickAt(dockTerm.X+dockTerm.W/2, dockTerm.Y+dockTerm.H/2)
		e.idle(600 * time.Millisecond)
		e.wait(t, "p3's screen", func() bool {
			st := a.hdt().screens[herdr.LocalHostID+"|p3"]
			return st != nil && strings.Contains(st.feed.State().Text, "hosts list sorted")
		})
		away()
		e.idle(1200 * time.Millisecond)
		shot(t, tt, "hdint-screen-"+scheme)
	}
}
