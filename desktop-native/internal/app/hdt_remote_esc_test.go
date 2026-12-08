package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdtEscFakeHost is a computer whose screen is up, keeping the keys it is
// sent.
func hdtEscFakeHost(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var keys []string
	mux := http.NewServeMux()
	mux.HandleFunc("/ws/screen", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		b, _ := json.Marshal(map[string]any{"type": "status", "bound": true, "width": 320, "height": 200})
		_ = c.Write(context.Background(), websocket.MessageText, b)
		for {
			_, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			var msg map[string]any
			if json.Unmarshal(data, &msg) == nil && msg["type"] == "key" {
				k, _ := msg["key"].(string)
				mu.Lock()
				keys = append(keys, k)
				mu.Unlock()
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), keys...)
	}
}

// TestHdtRemoteEscGoesThere: Esc pressed on another computer's screen, on
// the Remote Screen page, goes there (X: @Tomyu_2034). The window takes a
// bare Escape as a shortcut (view.go), and a key the window claims never
// reaches HandleInput, so the picture's own handler never saw it and Esc
// did nothing there. With the picture unfocused, Escape is the window's.
func TestHdtRemoteEscGoesThere(t *testing.T) {
	theme.RegisterFonts()
	srv, sent := hdtEscFakeHost(t)
	live := herdr.NewScreenLive(&herdr.Backend{HostID: "win", Base: srv.URL}, func() {}, func(string) {})
	t.Cleanup(live.Close)
	for deadline := time.Now().Add(10 * time.Second); live.State().Phase != herdr.ScreenLivePhase; {
		if time.Now().After(deadline) {
			t.Fatalf("the screen never came up: %+v", live.State())
		}
		time.Sleep(20 * time.Millisecond)
	}

	a := &App{}
	for _, focused := range []bool{true, false} {
		st := &hdtRemoteState{live: live, focusReq: focused}
		windowEsc := 0
		tt := ui.NewTester(func(c *ui.Context) {
			p := a.palette(c)
			// As view.go's shortcuts: the window closes things with a bare Escape.
			if c.Shortcut(0, ui.KeyEscape) {
				windowEsc++
			}
			ui.Box(c).Fill().Children(func() { a.hdtRemoteSurface(c, p, st, 320, 200, 0, 0, false) })
		}, 400, 300)
		tt.Frame()
		tt.Frame()
		if st.focused != focused {
			t.Fatalf("the picture focused %v, want %v", st.focused, focused)
		}
		before := len(sent())
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if !focused {
			time.Sleep(200 * time.Millisecond)
			if got := sent()[before:]; len(got) != 0 {
				t.Errorf("unfocused: Esc went there as %q; it is the window's", got)
			}
			if windowEsc != 1 {
				t.Errorf("unfocused: the window's Escape ran %d times, want 1", windowEsc)
			}
			continue
		}
		for deadline := time.Now().Add(5 * time.Second); !slices.Contains(sent()[before:], "escape"); {
			if time.Now().After(deadline) {
				t.Fatalf("Esc never reached the computer: sent %q (the window's Escape ran %d times)", sent()[before:], windowEsc)
			}
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)
		if got := sent()[before:]; len(got) != 1 {
			t.Errorf("one Esc went there as %q, want once", got)
		}
		if windowEsc != 0 {
			t.Errorf("the window's Escape ran %d times while the picture had the keys", windowEsc)
		}
	}
}
