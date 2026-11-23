package threads

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/genreg"
)

// TestLocalHubWhileNodeIdle (G7 part 6): with the lazy child idle, Go's hub
// serves /ws/threads alone — Node's snapshot, broadcasts with their side
// effects, frames Node ignores, a stop with no generation — and a send asks
// for Node, opens the client there (Node's snapshot for it dropped) and
// reaches Node's handler; Node's broadcasts then reach the client Go opened.
func TestLocalHubWhileNodeIdle(t *testing.T) {
	t.Setenv("ALMA_GO_TURN_BEGIN", "1")
	log := &ctlLog{}
	node := &ctlNode{log: log, conns: make(chan *websocket.Conn, 1), envs: make(chan envelope, 64)}
	nodeSrv := httptest.NewServer(node)
	t.Cleanup(nodeSrv.Close)
	gate := make(chan struct{})
	var once sync.Once
	var idle atomic.Bool
	idle.Store(true)
	var demanded atomic.Value
	waitReady := func(ctx context.Context) error {
		select {
		case <-gate:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	svc := New(func() string { return "ws" + strings.TrimPrefix(nodeSrv.URL, "http") }, "s3cret", waitReady, nil, nil)
	db := idleStopDB(t)
	svc.EnableControls(&Controls{Gen: &genreg.Registry{}, Bridge: &ctlBridge{log: log}, Runner: &ctlRunner{log: log}, DB: func() *sql.DB { return db }})
	svc.LocalHub = idle.Load
	svc.Demand = func(reason string) {
		demanded.Store(reason)
		idle.Store(false)
		once.Do(func() { close(gate) })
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
		t.Cleanup(func() { c.Close(websocket.StatusNormalClosure, "") })
		return c
	}
	wantPrefix := func(c *websocket.Conn, prefix string) {
		t.Helper()
		if got := read(t, c); !strings.HasPrefix(got, prefix) {
			t.Fatalf("got %s\nwant %s…", got, prefix)
		}
	}

	c1 := dial()
	wantPrefix(c1, `{"type":"generating_snapshot","data":{"ids":[],"compacting":[]}}`)
	svc.IdleSync("context_compaction_started", map[string]any{"threadId": "thA"})
	wantPrefix(c1, `{"type":"context_compaction_started","data":{"threadId":"thA"},"timestamp":"`)
	c2 := dial()
	wantPrefix(c2, `{"type":"generating_snapshot","data":{"ids":[],"compacting":["thA"]}}`)

	// Ignored, then the reset of a thread no generation owns.
	if err := c1.Write(ctx, websocket.MessageText, []byte(`{"type":"ping"}`)); err != nil {
		t.Fatal(err)
	}
	if err := c1.Write(ctx, websocket.MessageText, []byte(`{"type":"stop_generation","data":{"threadId":"th1"}}`)); err != nil {
		t.Fatal(err)
	}
	reset := `{"type":"thread_generating","data":{"id":"th1","isGenerating":false,"reason":"reset"},"timestamp":"`
	wantPrefix(c1, reset)
	wantPrefix(c2, reset)
	var gen int
	if err := db.QueryRow(`SELECT is_generating FROM chat_threads WHERE id = 'th1'`).Scan(&gen); err != nil || gen != 0 {
		t.Fatalf("th1 is_generating %d (%v)", gen, err)
	}
	if r := demanded.Load(); r != nil {
		t.Fatalf("Node asked for while serving alone: %v", r)
	}

	// A send: Node is asked for, the client opened there, the frame handled there.
	if err := c1.Write(ctx, websocket.MessageText, []byte(`{"type":"generate_response","data":{"threadId":"th9","userMessage":{"role":"user","parts":[]}}}`)); err != nil {
		t.Fatal(err)
	}
	up := <-node.conns
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(strings.Join(log.snapshot(), "\n"), "node:message generate_response") {
		if time.Now().After(deadline) {
			t.Fatalf("the send never reached Node: %v", log.snapshot())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if r, _ := demanded.Load().(string); r != "ws /ws/threads generate_response" {
		t.Fatalf("demand reason %q", r)
	}
	if svc.LocalOpen() {
		t.Fatal("still local after the bridge connected")
	}
	// Node's broadcast reaches both; Node's snapshot for c1 did not.
	if err := up.Write(ctx, websocket.MessageText, []byte(`{"type":"thread_updated","data":{"id":"th9"}}`)); err != nil {
		t.Fatal(err)
	}
	wantPrefix(c1, `{"type":"thread_updated"`)
	wantPrefix(c2, `{"type":"thread_updated"`)
}
