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

// Node's broadcasts reach every Go client over one upstream connection,
// which is redialed after it drops (OnUpstreamReconnect fires then).
func TestUpstreamFanOutAndReconnect(t *testing.T) {
	conns := make(chan *websocket.Conn, 4)
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conns <- c
		_, _, _ = c.Read(context.Background()) // until closed
	}))
	defer node.Close()
	var reconnects atomic.Int32
	ch := &Channel{
		Name:                "t",
		Upstream:            func() string { return "ws" + strings.TrimPrefix(node.URL, "http") },
		OnUpstreamReconnect: func() { reconnects.Add(1) },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go ch.RunUpstream(ctx)
	front := httptest.NewServer(ch)
	defer front.Close()

	dial := func() *websocket.Conn {
		dctx, c := context.WithTimeout(ctx, 5*time.Second)
		defer c()
		conn, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(front.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	a, b := dial(), dial()
	defer a.CloseNow()
	defer b.CloseNow()
	for i := 0; i < 200 && ch.Clients() < 2; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	up := <-conns
	read := func(c *websocket.Conn) string {
		rctx, cl := context.WithTimeout(ctx, 5*time.Second)
		defer cl()
		_, m, err := c.Read(rctx)
		if err != nil {
			t.Fatal(err)
		}
		return string(m)
	}
	_ = up.Write(ctx, websocket.MessageText, []byte(`{"type":"settings_updated"}`))
	if read(a) != `{"type":"settings_updated"}` || read(b) != `{"type":"settings_updated"}` {
		t.Fatal("fan-out")
	}

	up.Close(websocket.StatusGoingAway, "node restarting")
	up2 := <-conns
	for i := 0; i < 200 && reconnects.Load() == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if reconnects.Load() != 1 {
		t.Fatalf("reconnects = %d", reconnects.Load())
	}
	_ = up2.Write(ctx, websocket.MessageText, []byte(`after`))
	if read(a) != "after" {
		t.Fatal("after reconnect")
	}
	// Clients stayed connected across Node's restart.
	if ch.Clients() != 2 {
		t.Fatalf("clients = %d", ch.Clients())
	}
}

func TestAdmitCanRefuse(t *testing.T) {
	ch := &Channel{Name: "t", Admit: func(c *Client) bool {
		c.Close(4403, "device_revoked")
		return false
	}}
	front := httptest.NewServer(ch)
	defer front.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(front.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.Read(ctx)
	if websocket.CloseStatus(err) != 4403 {
		t.Fatalf("%v", err)
	}
}

// TestAwaitHandover (G19): a client taken while Node was idle (/ws/memory
// before the wake) gets Node's broadcasts only through the upstream; a
// request to the woken Node waits until the upstream has connected, so
// what Node broadcasts for it reaches the client.
func TestAwaitHandover(t *testing.T) {
	conns := make(chan *websocket.Conn, 1)
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conns <- c
		_, _, _ = c.Read(context.Background())
	}))
	defer node.Close()
	gate := make(chan struct{})
	var idle atomic.Bool
	idle.Store(true)
	ch := &Channel{
		Name:     "memory",
		Upstream: func() string { return "ws" + strings.TrimPrefix(node.URL, "http") },
		WaitReady: func(ctx context.Context) error {
			select {
			case <-gate:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
		Idle: idle.Load,
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go ch.RunUpstream(ctx)
	front := httptest.NewServer(ch)
	defer front.Close()

	// No client: no wait, though the upstream never connected.
	quick := make(chan struct{})
	go func() { ch.AwaitHandover(ctx); close(quick) }()
	select {
	case <-quick:
	case <-time.After(time.Second):
		t.Fatal("waited with no client")
	}

	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(front.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	for i := 0; i < 200 && ch.Clients() < 1; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	idle.Store(false) // the wake
	done := make(chan struct{})
	go func() { ch.AwaitHandover(ctx); close(done) }()
	select {
	case <-done:
		t.Fatal("returned before the upstream connected")
	case <-time.After(150 * time.Millisecond):
	}
	close(gate)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting after the upstream connected")
	}
	var up *websocket.Conn
	select {
	case up = <-conns:
	default:
		t.Fatal("returned before Node had the upstream")
	}
	_ = up.Write(ctx, websocket.MessageText, []byte(`{"type":"message_added"}`))
	rctx, cl := context.WithTimeout(ctx, 5*time.Second)
	defer cl()
	if _, m, err := conn.Read(rctx); err != nil || string(m) != `{"type":"message_added"}` {
		t.Fatalf("got %q (%v)", m, err)
	}
}
