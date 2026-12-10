package wshub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestG237Rearm: an upstream that drops while the lazy child is idle again
// (parked) leaves the channel as before the first wake: the next wake's
// AwaitHandover waits for the upstream again. A drop while Node is wanted
// (a crash) and the kill switch keep the handover done.
func TestG237Rearm(t *testing.T) {
	for _, c := range []struct {
		name   string
		parked bool
		kill   bool
		waits  bool
	}{
		{"parked", true, false, true},
		{"crash", false, false, false},
		{"kill switch", true, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.kill {
				t.Setenv("ALMA_NODE_PARK_REARM", "1")
			}
			conns := make(chan *websocket.Conn, 2)
			node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				conns <- conn
				_, _, _ = conn.Read(context.Background())
			}))
			defer node.Close()
			var gate atomic.Pointer[chan struct{}]
			open := make(chan struct{})
			close(open)
			gate.Store(&open)
			var idle atomic.Bool
			downs := make(chan struct{}, 2)
			ch := &Channel{
				Name:     "memory",
				Upstream: func() string { return "ws" + strings.TrimPrefix(node.URL, "http") },
				WaitReady: func(ctx context.Context) error {
					select {
					case <-*gate.Load():
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				},
				Idle:           idle.Load,
				OnUpstreamDown: func() { downs <- struct{}{} },
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go ch.RunUpstream(ctx)
			var up *websocket.Conn
			select {
			case up = <-conns:
			case <-time.After(5 * time.Second):
				t.Fatal("the upstream never connected")
			}
			for i := 0; i < 500 && !ch.everUp.Load(); i++ {
				time.Sleep(5 * time.Millisecond)
			}
			if !ch.everUp.Load() {
				t.Fatal("everUp not set")
			}
			if c.parked {
				shut := make(chan struct{})
				gate.Store(&shut) // the parked child is not ready again
				idle.Store(true)
			}
			up.CloseNow()
			select {
			case <-downs:
			case <-time.After(5 * time.Second):
				t.Fatal("the drop was not seen")
			}
			deadline := time.Now().Add(2 * time.Second)
			for ch.everUp.Load() == c.waits && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			if got := !ch.everUp.Load(); got != c.waits {
				t.Fatalf("rearmed = %v, want %v", got, c.waits)
			}
		})
	}
}
