package herdr

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenURL(t *testing.T) {
	var got map[string]any
	answer := func(w http.ResponseWriter, status int, body string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
	reply := `{"ok":true,"window":{"id":4242,"app":"Google Chrome","title":"Artifact"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/herdr/open-url" || r.Method != http.MethodPost {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("<html>"))
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		answer(w, 200, reply)
	}))
	defer srv.Close()
	b := &Backend{Base: srv.URL, HTTP: srv.Client()}
	ctx := context.Background()

	r, err := b.OpenURL(ctx, "https://claude.ai/artifact/x")
	win := r.Window
	if err != nil || win == nil || win.ID != 4242 || win.App != "Google Chrome" || win.Title != "Artifact" || r.ChromeTab != 0 {
		t.Fatalf("OpenURL = %+v, %v", r, err)
	}
	if got["url"] != "https://claude.ai/artifact/x" || got["chrome"] != true {
		t.Fatalf("sent %v", got)
	}

	// Not a Mac: opened, but no window to show alone.
	reply = `{"ok":true}`
	if r, err := b.OpenURL(ctx, "https://a.b"); err != nil || r.Window != nil || r.ChromeTab != 0 {
		t.Fatalf("no window: %+v, %v", r, err)
	}

	// Its Chrome Relay is connected: a tab of that Chrome.
	reply = `{"ok":true,"chrome":{"tabId":812}}`
	if r, err := b.OpenURL(ctx, "https://a.b"); err != nil || r.ChromeTab != 812 || r.Window != nil {
		t.Fatalf("chrome tab: %+v, %v", r, err)
	}

	// An older Alma: its web app answers the unknown route.
	old := &Backend{Base: srv.URL + "/old", HTTP: srv.Client()}
	if _, err := old.OpenURL(ctx, "https://a.b"); !errors.Is(err, ErrOpenURLUnsupported) {
		t.Fatalf("old Alma: %v", err)
	}
}

func TestScreenLiveWindowStatus(t *testing.T) {
	l := &ScreenLive{st: ScreenLiveState{Phase: ScreenConnecting}}
	l.rtc = &rtcLink{closed: true}
	l.receive(map[string]any{"type": "status", "bound": true, "width": 1200.0, "height": 800.0,
		"window": map[string]any{"id": 7.0, "app": "Safari", "title": "Docs"}})
	st := l.State()
	if st.Window == nil || st.Window.ID != 7 || st.Window.Title != "Docs" || st.WindowClosed {
		t.Fatalf("window status: %+v", st)
	}
	l.receive(map[string]any{"type": "status", "bound": true, "width": 1512.0, "height": 982.0, "windowClosed": true})
	st = l.State()
	if st.Window != nil || !st.WindowClosed {
		t.Fatalf("closed: %+v", st)
	}
}

func TestBrowserLiveReceive(t *testing.T) {
	l := &BrowserLive{st: BrowserLiveState{Phase: ScreenConnecting}}
	l.receive(map[string]any{"type": "status", "bound": true, "url": "https://a.b/", "title": "A", "loading": false})
	l.receive(map[string]any{"type": "frame", "data": "/9j/", "width": 1280.0, "height": 720.0, "seq": 1.0})
	l.receive(map[string]any{"type": "tabs", "activeId": "7", "tabs": []any{
		map[string]any{"id": "7", "url": "https://a.b/", "title": "A"},
		map[string]any{"id": "9", "url": "", "title": "", "loading": true},
	}})
	st := l.State()
	if st.Phase != ScreenLivePhase || st.Width != 1280 || st.Height != 720 || st.StillSeq != 1 || len(st.Still) == 0 {
		t.Fatalf("live: %+v", st)
	}
	if len(st.Tabs) != 2 || st.ActiveID != "7" || st.URL != "https://a.b/" || st.Title != "A" {
		t.Fatalf("tabs: %+v", st)
	}
	// The strip moves to the other tab: its page shows, not the last frame.
	l.receive(map[string]any{"type": "tabs", "activeId": "9", "tabs": []any{
		map[string]any{"id": "7", "url": "https://a.b/", "title": "A"},
		map[string]any{"id": "9", "url": "", "title": "", "loading": true},
	}})
	if st := l.State(); st.Still != nil || st.URL != "" || !st.Loading {
		t.Fatalf("switched: %+v", st)
	}
	l.receive(map[string]any{"type": "status", "bound": false, "error": "The tab was closed"})
	if st := l.State(); st.Phase != ScreenUnbound || st.Error != "The tab was closed" {
		t.Fatalf("closed: %+v", st)
	}
}
