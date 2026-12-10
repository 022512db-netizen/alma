package threads

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/genreg"
)

// TestG237ParkedHubBackInGo: after Node woke for a send and was parked
// (the lazy child idle again, the bridge dropped), the clients reconnect to
// Go's hub alone, as before the first wake; the next send wakes Node again
// and reaches its handler. With the kill switch the hub stays Node's.
func TestG237ParkedHubBackInGo(t *testing.T) {
	for _, kill := range []bool{false, true} {
		name := "rearm"
		if kill {
			name = "kill switch"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("ALMA_GO_TURN_BEGIN", "1")
			if kill {
				t.Setenv("ALMA_NODE_PARK_REARM", "1")
			}
			log := &ctlLog{}
			node := &ctlNode{log: log, conns: make(chan *websocket.Conn, 2), envs: make(chan envelope, 64)}
			nodeSrv := httptest.NewServer(node)
			t.Cleanup(nodeSrv.Close)
			var gate atomic.Pointer[chan struct{}]
			shut := make(chan struct{})
			gate.Store(&shut)
			var idle atomic.Bool
			idle.Store(true)
			var demands atomic.Int32
			waitReady := func(ctx context.Context) error {
				select {
				case <-*gate.Load():
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			svc := New(func() string { return "ws" + strings.TrimPrefix(nodeSrv.URL, "http") }, "s3cret", waitReady, nil, nil)
			db := idleStopDB(t)
			svc.EnableControls(&Controls{Gen: &genreg.Registry{}, Bridge: &ctlBridge{log: log}, Runner: &ctlRunner{log: log}, DB: func() *sql.DB { return db }})
			svc.LocalHub = idle.Load
			svc.Demand = func(string) {
				if idle.Swap(false) {
					demands.Add(1)
					close(*gate.Load()) // wakes a WaitReady already waiting
				}
			}
			svc.Channel.Idle = svc.LocalOpen
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			go svc.Channel.RunUpstream(ctx)
			front := httptest.NewServer(svc.Channel)
			t.Cleanup(front.Close)
			dial := func() *websocket.Conn {
				c, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(front.URL, "http"), nil)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { c.CloseNow() })
				return c
			}
			send := func(c *websocket.Conn, thread string) {
				t.Helper()
				if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"generate_response","data":{"threadId":"`+thread+`","userMessage":{"role":"user","parts":[]}}}`)); err != nil {
					t.Fatal(err)
				}
			}
			reached := func(n int) {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for strings.Count(strings.Join(log.snapshot(), "\n"), "node:message generate_response") < n {
					if time.Now().After(deadline) {
						t.Fatalf("send %d never reached Node: %v", n, log.snapshot())
					}
					time.Sleep(5 * time.Millisecond)
				}
			}

			c1 := dial()
			if got := read(t, c1); !strings.HasPrefix(got, `{"type":"generating_snapshot"`) {
				t.Fatalf("first frame %s", got)
			}
			send(c1, "th1")
			up := <-node.conns
			reached(1)
			if svc.LocalOpen() {
				t.Fatal("still local after the bridge connected")
			}

			// Park: idle again, not ready, the bridge dropped.
			shut2 := make(chan struct{})
			gate.Store(&shut2)
			idle.Store(true)
			up.CloseNow()
			rctx, rcancel := context.WithTimeout(ctx, 5*time.Second)
			defer rcancel()
			for {
				if _, _, err := c1.Read(rctx); err != nil {
					if rctx.Err() != nil {
						t.Fatal("the bridged client was not closed")
					}
					break
				}
			}
			deadline := time.Now().Add(2 * time.Second)
			for !svc.LocalOpen() && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			if svc.LocalOpen() == kill {
				t.Fatalf("LocalOpen after the park = %v (kill switch %v)", svc.LocalOpen(), kill)
			}
			if kill {
				return
			}

			// Back in Go: a reconnecting client is served alone.
			c2 := dial()
			if got := read(t, c2); !strings.HasPrefix(got, `{"type":"generating_snapshot","data":{"ids":[],"compacting":[]}}`) {
				t.Fatalf("snapshot after the park %s", got)
			}
			if demands.Load() != 1 {
				t.Fatalf("Node asked for %d times before the second send", demands.Load())
			}
			// The next send wakes Node again and reaches it.
			send(c2, "th2")
			select {
			case <-node.conns:
			case <-time.After(5 * time.Second):
				t.Fatal("the bridge did not connect again")
			}
			reached(2)
			if demands.Load() != 2 {
				t.Fatalf("demands %d, want 2", demands.Load())
			}
		})
	}
}
