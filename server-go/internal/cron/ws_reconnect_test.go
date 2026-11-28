package cron

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A socket the server drops is redialled: the writer goroutine used to sit
// waiting for a frame that never came, and the loop waited on it for good,
// so cron stayed without /ws/threads (every isolated run failing with
// "WebSocket not connected") until a restart (pseudoyu, the threads bridge
// lost under load).
func TestDroppedSocketIsRedialled(t *testing.T) {
	for _, via := range []string{"retry", "a run"} {
		t.Run(via, func(t *testing.T) {
			retry := time.Hour // a run's kick redials, not the timer
			if via == "retry" {
				retry = 100 * time.Millisecond
			}
			var dials atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := dials.Add(1)
				c, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer c.CloseNow()
				if n == 1 {
					time.Sleep(100 * time.Millisecond)
					c.CloseNow() // dropped, as by the bridge going down
					return
				}
				for {
					if _, _, err := c.Read(r.Context()); err != nil {
						return
					}
				}
			}))
			defer srv.Close()
			s := &Service{Now: time.Now, wsRetry: retry, WSURL: func() string { return "ws" + strings.TrimPrefix(srv.URL, "http") }}
			defer s.Stop()
			s.Start(t.TempDir(), "UTC")
			for end := time.Now().Add(5 * time.Second); dials.Load() < 1 && time.Now().Before(end); {
				time.Sleep(10 * time.Millisecond)
			}
			// Let the first socket open and be dropped.
			for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				s.mu.Lock()
				open := s.wsOpenNow()
				s.mu.Unlock()
				if !open && dials.Load() == 1 {
					time.Sleep(300 * time.Millisecond)
					break
				}
			}
			if via == "retry" {
				for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
					s.mu.Lock()
					open := s.wsOpenNow()
					s.mu.Unlock()
					if open {
						break
					}
				}
			} else {
				ok := false
				s.run(func(tk *task) { ok = s.wsConnect(tk) })
				if !ok {
					t.Fatal("wsConnect: the dropped socket did not reconnect")
				}
			}
			s.mu.Lock()
			open := s.wsOpenNow()
			s.mu.Unlock()
			if dials.Load() != 2 || !open {
				t.Fatalf("dials %d, open %v", dials.Load(), open)
			}
		})
	}
}
