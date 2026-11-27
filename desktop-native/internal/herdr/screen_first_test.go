package herdr

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A first read that fails (a tunnel still dialling) and a push socket that
// stays silent: the screen still comes from the next read, long before the
// socket's watchdog gives up (Discord: tangcuyu).
func TestScreenFeedReadsAgainUntilTheFirstScreen(t *testing.T) {
	old := ScreenFirstRetry
	ScreenFirstRetry = 50 * time.Millisecond
	defer func() { ScreenFirstRetry = old }()

	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/herdr/screen" {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			<-r.Context().Done() // silent
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if reads.Add(1) <= 2 { // pane.layout and the first pane.read
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"host_unreachable"}`))
			return
		}
		_, _ = w.Write([]byte(`{"result":{"read":{"text":"$ ok"}}}`))
	}))
	defer srv.Close()

	changed := make(chan struct{}, 8)
	f := NewScreenFeed(&Backend{Base: srv.URL, HTTP: srv.Client()}, "p1", nil, func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	defer f.Close()
	deadline := time.After(2 * time.Second)
	for f.State().Text != "$ ok" {
		select {
		case <-changed:
		case <-deadline:
			t.Fatalf("no screen within 2s (watchdog %v); state %+v", ScreenWatchdog, f.State())
		}
	}
}

// A read that comes back late never covers what the push already showed.
func TestScreenFeedFirstReadKeepsAPush(t *testing.T) {
	f := &ScreenFeed{}
	pushed := "pushed"
	f.apply(&pushed, -1, -1)
	if !f.hasScreen() {
		t.Fatal("a push is a screen")
	}
	empty := ""
	g := &ScreenFeed{}
	g.apply(&empty, -1, -1)
	if !g.hasScreen() {
		t.Fatal("an empty screen is a screen too")
	}
}
