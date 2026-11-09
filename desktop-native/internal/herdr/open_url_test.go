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

	win, err := b.OpenURL(ctx, "https://claude.ai/artifact/x")
	if err != nil || win == nil || win.ID != 4242 || win.App != "Google Chrome" || win.Title != "Artifact" {
		t.Fatalf("OpenURL = %+v, %v", win, err)
	}
	if got["url"] != "https://claude.ai/artifact/x" {
		t.Fatalf("sent %v", got)
	}

	// Not a Mac: opened, but no window to show alone.
	reply = `{"ok":true}`
	if win, err := b.OpenURL(ctx, "https://a.b"); err != nil || win != nil {
		t.Fatalf("no window: %+v, %v", win, err)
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
