//go:build e2e

package app

// The herdr screen views (H3) against a fake herdr host serving the same
// fixtures as the Electron references (h3-out/hdt-ref.mjs): the local
// pane's colored screen, its scrollback, the remote screen and the docked
// simulator with its picker, light and dark.

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type hdtFixtures struct {
	Screen  string `json:"screen"`
	History string `json:"history"`
	Sims    []any  `json:"sims"`
	desk    []byte
	phone   []byte
}

// hdtFixtureDir is h3-out: next to the copy locally, or testdata when the
// files were copied in.
func hdtLoadFixtures(t *testing.T) *hdtFixtures {
	t.Helper()
	dir := "testdata/hdt"
	raw, err := os.ReadFile(filepath.Join(dir, "fixtures.json"))
	if err != nil {
		t.Fatalf("fixtures: %v", err)
	}
	var f hdtFixtures
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	f.desk, _ = os.ReadFile(filepath.Join(dir, "desk.jpg"))
	f.phone, _ = os.ReadFile(filepath.Join(dir, "phone.jpg"))
	if len(f.desk) == 0 || len(f.phone) == 0 {
		t.Fatal("no stills")
	}
	return &f
}

// hdtFakeHost is a herdr host: the RPCs, the simulators and the sockets.
func hdtFakeHost(t *testing.T, f *hdtFixtures, onRPC ...func(method string, params map[string]any)) *httptest.Server {
	js := func(w http.ResponseWriter, v any) {
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	ws := func(w http.ResponseWriter, r *http.Request, msgs ...map[string]any) {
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
	mux := http.NewServeMux()
	mux.HandleFunc("/api/herdr/rpc", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, fn := range onRPC {
			fn(body.Method, body.Params)
		}
		switch body.Method {
		case "pane.layout":
			js(w, map[string]any{"result": map[string]any{"layout": map[string]any{"panes": []any{map[string]any{"pane_id": "p1", "rect": map[string]any{"width": 90, "height": 30}}}}}})
		case "pane.read":
			text := f.Screen
			if body.Params["source"] == "recent" {
				text = f.History
			}
			js(w, map[string]any{"result": map[string]any{"read": map[string]any{"text": text}}})
		default:
			js(w, map[string]any{"result": map[string]any{}})
		}
	})
	mux.HandleFunc("/api/simulators", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"devices": f.Sims})
	})
	mux.HandleFunc("/ws/herdr/screen", func(w http.ResponseWriter, r *http.Request) {
		ws(w, r, map[string]any{"type": "screen", "seq": 1, "cols": 90, "rows": 30, "read": map[string]any{"text": f.Screen}})
	})
	mux.HandleFunc("/ws/screen", func(w http.ResponseWriter, r *http.Request) {
		ws(w, r, map[string]any{"type": "status", "bound": true, "width": 1440, "height": 900},
			map[string]any{"type": "frame", "data": base64.StdEncoding.EncodeToString(f.desk)})
	})
	mux.HandleFunc("/ws/simulator/", func(w http.ResponseWriter, r *http.Request) {
		ws(w, r, map[string]any{"type": "status", "state": "live", "name": "iPhone 17 Pro"},
			map[string]any{"type": "viewport", "width": 402, "height": 874},
			map[string]any{"type": "frame", "data": base64.StdEncoding.EncodeToString(f.phone)})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// hdtE2E is an App with nothing but the herdr views, a tester of w×h at
// 2x, and the pump that runs its posted work.
func hdtE2E(t *testing.T, w, h int, view func(a *App, c *ui.Context, p *theme.Palette)) (*App, *pump, *ui.Tester) {
	theme.RegisterFonts()
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	p := &pump{ch: make(chan func(), 1024)}
	a := &App{}
	a.post = p.post
	tt := ui.NewTester(func(c *ui.Context) {
		pal := a.palette(c)
		ui.Row(c).Fill().Background(pal.Background).TextColor(pal.Foreground).Children(func() { view(a, c, pal) })
	}, w, h)
	tt.SetScale(2)
	return a, p, tt
}

// hdtSettle runs posted work and frames for d.
func hdtSettle(p *pump, tt *ui.Tester, d time.Duration) {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		select {
		case fn := <-p.ch:
			fn()
		case <-time.After(8 * time.Millisecond):
			tt.Advance(16 * time.Millisecond)
		}
	}
}

func TestE2EHdtScreen(t *testing.T) {
	f := hdtLoadFixtures(t)
	srv := hdtFakeHost(t, f)
	pane := &hdtPane{HostID: herdr.LocalHostID, HostName: "This Mac", ID: "p1", AgentStatus: "idle", Backend: &herdr.Backend{HostID: herdr.LocalHostID, Base: srv.URL}}
	a, p, tt := hdtE2E(t, 1014, 742, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtScreen(c, pal, pane) })
	})
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		p.until(t, "the screen", 10*time.Second, tt, func() bool {
			st := a.hdt().screens[pane.HostID+"|"+pane.ID]
			return st != nil && strings.Contains(st.feed.State().Text, "README.md")
		})
		tt.Move(2, 2)
		hdtSettle(p, tt, 600*time.Millisecond)
		shot(t, tt, "hdt-screen-"+scheme)
		// The wheel up reaches the scrollback.
		for i := 0; i < 6; i++ {
			tt.Scroll(300, 200, 0, -2000)
			hdtSettle(p, tt, 250*time.Millisecond)
		}
		hdtSettle(p, tt, 800*time.Millisecond)
		st := a.hdt().screens[pane.HostID+"|"+pane.ID]
		if st.history == nil || *st.history == "" {
			t.Errorf("%s: no scrollback after the wheel", scheme)
		}
		shot(t, tt, "hdt-screen-history-"+scheme)
		// A click on the prompt takes the keyboard: the reference's click
		// scrolls it into view (to the end, history kept), as here (m2).
		st.scrollY, st.pinned = st.maxY, true
		hdtSettle(p, tt, 120*time.Millisecond)
		tt.ClickAt(100, 652) // the cwd line, as the reference
		hdtSettle(p, tt, 400*time.Millisecond)
		if !st.focused {
			t.Errorf("%s: a click did not focus the terminal", scheme)
		}
		shot(t, tt, "hdt-screen-focused-"+scheme)
		tt.Key(0, ui.KeyEscape)
		tt.SetFocused(false)
		tt.SetFocused(true)
		tt.ClickAt(1000, 735) // off the text: blur
		hdtSettle(p, tt, 200*time.Millisecond)
		st.history, st.pinned = nil, true // the reference's next pass is a new page (m2)
		hdtSettle(p, tt, 200*time.Millisecond)
	}
}

// Escape in a focused herdr screen reaches the program in the pane (a
// coding agent's TUI cancels with it): the window's own Escape shortcut
// (view.go) used to take it first. Unfocused, the window keeps it.
func TestE2EHdtScreenEscape(t *testing.T) {
	f := hdtLoadFixtures(t)
	var mu sync.Mutex
	var keys []string
	srv := hdtFakeHost(t, f, func(method string, params map[string]any) {
		if method != "pane.send_keys" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, k := range params["keys"].([]any) {
			keys = append(keys, k.(string))
		}
	})
	sent := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), keys...)
	}
	pane := &hdtPane{HostID: herdr.LocalHostID, HostName: "This Mac", ID: "p1", AgentStatus: "idle", Backend: &herdr.Backend{HostID: herdr.LocalHostID, Base: srv.URL}}
	windowEsc, hide := 0, false
	a, p, tt := hdtE2E(t, 1014, 742, func(a *App, c *ui.Context, pal *theme.Palette) {
		if c.Shortcut(0, ui.KeyEscape) { // as App.shortcuts
			windowEsc++
		}
		if hide {
			return
		}
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtScreen(c, pal, pane) })
	})
	p.until(t, "the screen", 10*time.Second, tt, func() bool {
		st := a.hdt().screens[pane.HostID+"|"+pane.ID]
		return st != nil && strings.Contains(st.feed.State().Text, "README.md")
	})
	st := a.hdt().screens[pane.HostID+"|"+pane.ID]
	tt.ClickAt(100, 652)
	hdtSettle(p, tt, 300*time.Millisecond)
	if !st.focused {
		t.Fatal("a click did not focus the terminal")
	}
	tt.Key(0, ui.KeyEscape)
	p.until(t, "esc sent", 5*time.Second, tt, func() bool { return slices.Contains(sent(), "esc") })
	if windowEsc != 0 {
		t.Errorf("the window took the terminal's Escape (%d)", windowEsc)
	}
	if n := len(sent()); n != 1 {
		t.Errorf("sent %v, want one esc", sent())
	}
	// Alt+Escape, which the window does not claim, goes as a key too.
	tt.Key(ui.Alt, ui.KeyEscape)
	p.until(t, "alt+esc sent", 5*time.Second, tt, func() bool { return slices.Contains(sent(), "alt+esc") })

	// Without the terminal, Escape is the window's: the shortcut above
	// does take it.
	hide = true
	hdtSettle(p, tt, 200*time.Millisecond)
	before := len(sent())
	tt.Key(0, ui.KeyEscape)
	hdtSettle(p, tt, 300*time.Millisecond)
	if windowEsc != 1 {
		t.Errorf("the window's Escape ran %d times without the terminal, want 1", windowEsc)
	}
	if len(sent()) != before {
		t.Errorf("a hidden terminal sent %v", sent()[before:])
	}
}

func TestE2EHdtRemote(t *testing.T) {
	f := hdtLoadFixtures(t)
	srv := hdtFakeHost(t, f)
	pane := &hdtPane{HostID: "mini", HostName: "Studio Mac", ID: "p1", Remote: true, Backend: &herdr.Backend{HostID: "mini", Base: srv.URL}}
	a, p, tt := hdtE2E(t, 1014, 781, func(a *App, c *ui.Context, pal *theme.Palette) { // m2: the pane starts at y 39 in the reference
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtRemoteScreen(c, pal, pane, func() {}) })
	})
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		p.until(t, "the remote still", 10*time.Second, tt, func() bool {
			st := a.hdt().remotes[pane.HostID]
			return st != nil && st.img != nil
		})
		tt.Move(2, 2)
		hdtSettle(p, tt, 500*time.Millisecond)
		shot(t, tt, "hdt-remote-"+scheme)
	}
}

func TestE2EHdtDock(t *testing.T) {
	f := hdtLoadFixtures(t)
	srv := hdtFakeHost(t, f)
	pane := &hdtPane{HostID: "mini", HostName: "Studio Mac", ID: "p1", Remote: true, Backend: &herdr.Backend{HostID: "mini", Base: srv.URL}}
	a, p, tt := hdtE2E(t, 340, 781, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Box(c).Grow(1)
		a.hdtSimulatorDock(c, pal, pane)
	})
	a.hdt().dock = &hdtDockPref{Host: "mini", UDID: "SIM1", Name: "iPhone 17 Pro"}
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		p.until(t, "the simulator still", 10*time.Second, tt, func() bool {
			st := a.hdt().sims[hdtSimKey("mini", "SIM1", false)]
			return st != nil && st.img != nil
		})
		tt.Move(2, 2)
		hdtSettle(p, tt, 500*time.Millisecond)
		shot(t, tt, "hdt-dock-"+scheme)
		if err := tt.Click("iPhone 17 Pro"); err != nil {
			t.Fatal(err)
		}
		p.until(t, "the picker", 10*time.Second, tt, func() bool { return tt.HasText("iPad Air 11-inch (M3)") })
		hdtSettle(p, tt, 400*time.Millisecond)
		shot(t, tt, "hdt-picker-"+scheme)
		tt.Key(0, ui.KeyEscape)
		hdtSettle(p, tt, 400*time.Millisecond)
		// The hardware menu.
		if err := tt.Click("Device buttons"); err != nil {
			t.Fatal(err)
		}
		hdtSettle(p, tt, 400*time.Millisecond)
		if !tt.HasText("Volume Up") || !tt.HasText("Shake") {
			t.Errorf("%s: hardware menu %q", scheme, tt.Texts())
		}
		shot(t, tt, "hdt-hardware-"+scheme)
		tt.Key(0, ui.KeyEscape)
		hdtSettle(p, tt, 400*time.Millisecond)
	}
}
