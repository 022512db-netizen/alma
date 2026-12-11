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
	if r, _ := demanded.Load().(string); r != "ws /ws/threads generate_response (no idle driver)" { // G352: the check that refused it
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

// localHubRig is TestLocalHubWhileNodeIdle's setup: an idle lazy child
// whose readiness opens with ready(), and a Demand that only records.
type localHubRig struct {
	svc      *Service
	node     *ctlNode
	log      *ctlLog
	idle     atomic.Bool
	demanded atomic.Value
	ready    func()
	dial     func() *websocket.Conn
}

func newLocalHubRig(t *testing.T) *localHubRig {
	t.Setenv("ALMA_GO_TURN_BEGIN", "1")
	r := &localHubRig{log: &ctlLog{}}
	r.node = &ctlNode{log: r.log, conns: make(chan *websocket.Conn, 1), envs: make(chan envelope, 64)}
	nodeSrv := httptest.NewServer(r.node)
	t.Cleanup(nodeSrv.Close)
	gate := make(chan struct{})
	var once sync.Once
	r.ready = func() { once.Do(func() { close(gate) }) }
	r.idle.Store(true)
	waitReady := func(ctx context.Context) error {
		select {
		case <-gate:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	r.svc = New(func() string { return "ws" + strings.TrimPrefix(nodeSrv.URL, "http") }, "s3cret", waitReady, nil, nil)
	db := idleStopDB(t)
	r.svc.EnableControls(&Controls{Gen: &genreg.Registry{}, Bridge: &ctlBridge{log: r.log}, Runner: &ctlRunner{log: r.log}, DB: func() *sql.DB { return db }})
	r.svc.LocalHub = r.idle.Load
	r.svc.Demand = func(reason string) {
		r.demanded.Store(reason)
		r.idle.Store(false)
	}
	r.svc.Channel.Idle = r.svc.LocalOpen
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go r.svc.Channel.RunUpstream(ctx)
	front := httptest.NewServer(r.svc.Channel)
	t.Cleanup(front.Close)
	r.dial = func() *websocket.Conn {
		c, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(front.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close(websocket.StatusNormalClosure, "") })
		return c
	}
	return r
}

// TestLocalHubHandoverWaitsForTheBridge (G7 part 6; the G21 lazy
// inventory's ~14 reds): a client Go's hub opened while Node was idle,
// then a request that wakes Node (the proxy, a bridge call). Node adds the
// bridge to its broadcast set when the bridge connects; a request that
// reached Node before that broadcast to no Go client (thread_created,
// message_added, reference_snippet_created never arrived). AwaitHandover
// holds the request until the bridge is up, and Node's broadcast for it
// then reaches the client.
func TestLocalHubHandoverWaitsForTheBridge(t *testing.T) {
	r := newLocalHubRig(t)
	c := r.dial()
	if got := read(t, c); !strings.HasPrefix(got, `{"type":"generating_snapshot"`) {
		t.Fatalf("first frame %s", got)
	}
	// A proxied request wakes Node: ready, but the bridge not dialed yet.
	r.svc.Demand("proxy POST /api/refs/snippets")
	done := make(chan struct{})
	go func() {
		r.svc.AwaitHandover(context.Background())
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("AwaitHandover returned before the bridge connected: Node's broadcast for the request would reach no Go client")
	case <-time.After(150 * time.Millisecond):
	}
	r.ready()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("AwaitHandover still waiting after the bridge connected")
	}
	var up *websocket.Conn
	select {
	case up = <-r.node.conns:
	default:
		t.Fatal("the request went on before Node had the bridge")
	}
	if err := up.Write(context.Background(), websocket.MessageText, []byte(`{"type":"reference_snippet_created","data":{"id":"s1"}}`)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, c); !strings.HasPrefix(got, `{"type":"reference_snippet_created"`) {
		t.Fatalf("got %s", got)
	}
	// The bridge up once: no wait from here on.
	quick := make(chan struct{})
	go func() { r.svc.AwaitHandover(context.Background()); close(quick) }()
	select {
	case <-quick:
	case <-time.After(time.Second):
		t.Fatal("AwaitHandover waited with the bridge up")
	}
}

// TestLocalHubNoClientNoWait: with no client Go's hub opened, a woken
// Node's request does not wait for the bridge.
func TestLocalHubNoClientNoWait(t *testing.T) {
	r := newLocalHubRig(t)
	r.svc.Demand("proxy GET /api/x")
	done := make(chan struct{})
	go func() { r.svc.AwaitHandover(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("AwaitHandover waited with no client")
	}
}

// TestLocalHubThrowingFrameGetsNodesErrorReply: a frame Node's handler
// throws on (not JSON; a stop with no data) is answered by Node's error
// reply to its sender, so Go's hub hands it to Node instead of dropping it.
func TestLocalHubThrowingFrameGetsNodesErrorReply(t *testing.T) {
	for _, frame := range []string{`not json {`, `null`, `{"type":"stop_generation"}`} {
		t.Run(frame, func(t *testing.T) {
			r := newLocalHubRig(t)
			c := r.dial()
			read(t, c) // Go's snapshot
			if err := c.Write(context.Background(), websocket.MessageText, []byte(frame)); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for r.demanded.Load() == nil {
				if time.Now().After(deadline) {
					t.Fatal("Node never asked for: the frame was dropped, its sender gets no error reply")
				}
				time.Sleep(5 * time.Millisecond)
			}
			r.ready()
			for !strings.Contains(strings.Join(r.log.snapshot(), "\n"), "node:message") {
				if time.Now().After(deadline) {
					t.Fatalf("the frame never reached Node: %v", r.log.snapshot())
				}
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
}
