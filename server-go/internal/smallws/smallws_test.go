package smallws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

func TestFrame(t *testing.T) {
	d := jsonx.NewObject()
	d.Set("serverName", "s")
	d.Set("list", []any{})
	at := time.Date(2026, 11, 21, 8, 9, 10, 5_000_000, time.FixedZone("x", 3600))
	if got := string(Frame("resource_updated", d, at)); got != `{"type":"resource_updated","data":{"serverName":"s","list":[]},"timestamp":"2026-11-21T07:09:10.005Z"}` {
		t.Fatal(got)
	}
}

func TestRegisterSwitches(t *testing.T) {
	cfg := Config{Addr: func() string { return "127.0.0.1:1" }}
	if h := Register(router.New("off"), cfg); h != nil || h.Owned() {
		t.Fatal("served with every group off")
	}
	for _, k := range []string{"ALMA_NODE_GEN_SMALL_WS", "ALMA_NODE_GEN_OWNER"} {
		t.Setenv(k, "1")
		if h := Register(router.New(""), cfg); h != nil {
			t.Fatalf("served with %s=1", k)
		}
		t.Setenv(k, "")
	}
	if h := Register(router.New(""), cfg); !h.Owned() {
		t.Fatal("not served")
	}
}

// fakeNode serves /ws/<name> and lets the test push frames to whoever is
// connected; it counts the connections per path.
type fakeNode struct {
	mu    sync.Mutex
	conns map[string][]*websocket.Conn
	opens map[string]*atomic.Int32
	open  map[string]*atomic.Int32 // currently connected
	srv   *httptest.Server
}

func newFakeNode(t *testing.T) *fakeNode {
	f := &fakeNode{conns: map[string][]*websocket.Conn{}, opens: map[string]*atomic.Int32{}, open: map[string]*atomic.Int32{}}
	for _, p := range []string{"/ws/memory", "/ws/skills", "/ws/mcp-resources", "/ws/debug-sse"} {
		f.opens[p], f.open[p] = &atomic.Int32{}, &atomic.Int32{}
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		f.mu.Lock()
		f.conns[r.URL.Path] = append(f.conns[r.URL.Path], c)
		f.mu.Unlock()
		f.opens[r.URL.Path].Add(1)
		f.open[r.URL.Path].Add(1)
		defer f.open[r.URL.Path].Add(-1)
		for {
			if _, _, err := c.Read(context.Background()); err != nil {
				return
			}
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeNode) send(t *testing.T, path, msg string) {
	t.Helper()
	f.mu.Lock()
	cs := append([]*websocket.Conn(nil), f.conns[path]...)
	f.mu.Unlock()
	for _, c := range cs {
		_ = c.Write(context.Background(), websocket.MessageText, []byte(msg))
	}
}

func dial(t *testing.T, h http.Handler) (*websocket.Conn, func() string) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c, func() string {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

func waitN(t *testing.T, what string, n *atomic.Int32, want int32) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for n.Load() != want {
		if time.Now().After(deadline) {
			t.Fatalf("%s = %d, want %d", what, n.Load(), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestChannels(t *testing.T) {
	f := newFakeNode(t)
	h := Register(router.New(""), Config{Addr: func() string { return strings.TrimPrefix(f.srv.URL, "http://") }})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.Run(ctx)

	_, mem := dial(t, h.Memory)
	_, mcp := dial(t, h.MCP)
	_, sk := dial(t, h.Skills)
	waitN(t, "memory upstream", f.open["/ws/memory"], 1)
	// Node's own events come through the upstream, Go's are sent here.
	f.send(t, "/ws/memory", `{"type":"message_added","data":{},"timestamp":"x"}`)
	if got := mem(); got != `{"type":"message_added","data":{},"timestamp":"x"}` {
		t.Fatal(got)
	}
	h.MemoryEvent("memory-sleep-started", jsonx.NewObject())
	if got := mem(); !strings.HasPrefix(got, `{"type":"memory-sleep-started","data":{},"timestamp":"`) {
		t.Fatal(got)
	}
	h.MCPEvent("ignored", nil)
	h.MCPEvent("resources_changed", map[string]any{"serverName": "s"})
	if got := mcp(); !strings.HasPrefix(got, `{"type":"resources_list_changed","data":{"serverName":"s"},"timestamp":"`) {
		t.Fatal(got)
	}
	h.MCPEvent("resource_updated", map[string]any{"serverName": "s"})
	if got := mcp(); !strings.HasPrefix(got, `{"type":"resource_updated",`) {
		t.Fatal(got)
	}
	h.SkillsEvent("skill_deleted", map[string]any{"id": "a"})
	if got := sk(); !strings.HasPrefix(got, `{"type":"skill_deleted","data":{"id":"a"},`) {
		t.Fatal(got)
	}
}

// Node's debug stream is held only while there is a client.
func TestDebugUpstreamWhileClients(t *testing.T) {
	f := newFakeNode(t)
	h := Register(router.New(""), Config{Addr: func() string { return strings.TrimPrefix(f.srv.URL, "http://") }})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.Run(ctx)
	path := "/ws/debug-sse"
	time.Sleep(100 * time.Millisecond)
	if n := f.opens[path].Load(); n != 0 {
		t.Fatalf("upstream dialed with no client: %d", n)
	}
	a, readA := dial(t, h.Debug.ch)
	b, readB := dial(t, h.Debug.ch)
	waitN(t, "open upstreams", f.open[path], 1)
	f.send(t, path, `{"line":"l1","source":"api"}`)
	if ga, gb := readA(), readB(); ga != `{"line":"l1","source":"api"}` || gb != ga {
		t.Fatal(ga, gb)
	}
	a.Close(websocket.StatusNormalClosure, "")
	time.Sleep(100 * time.Millisecond)
	if n := f.open[path].Load(); n != 1 {
		t.Fatalf("upstream closed with a client left: %d", n)
	}
	b.Close(websocket.StatusNormalClosure, "")
	waitN(t, "open upstreams", f.open[path], 0)
	_, readC := dial(t, h.Debug.ch)
	waitN(t, "open upstreams", f.open[path], 1)
	if n := f.opens[path].Load(); n != 2 {
		t.Fatalf("upstream dials = %d, want 2", n)
	}
	f.send(t, path, `{"line":"l2","source":"delta"}`)
	if got := readC(); got != `{"line":"l2","source":"delta"}` {
		t.Fatal(got)
	}
}

// TestDebugIdleTakesClient: while Node is idle a client is in at once and
// no upstream is dialed; once the child is up the upstream connects and
// Node's lines reach the client. With the kill switch the open waits.
func TestDebugIdleTakesClient(t *testing.T) {
	for _, kill := range []bool{false, true} {
		name := "idle"
		if kill {
			name = "kill switch"
		}
		t.Run(name, func(t *testing.T) {
			if kill {
				t.Setenv("ALMA_NODE_GEN_LAZY_DEBUGSSE", "1")
			}
			f := newFakeNode(t)
			var idle atomic.Bool
			idle.Store(true)
			up := make(chan struct{})
			h := Register(router.New(""), Config{
				Addr: func() string { return strings.TrimPrefix(f.srv.URL, "http://") },
				WaitReady: func(ctx context.Context) error {
					select {
					case <-up:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				},
				Idle: idle.Load,
			})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			h.Run(ctx)
			path := "/ws/debug-sse"
			srv := httptest.NewServer(h.Debug.ch)
			t.Cleanup(srv.Close)
			dctx, dcancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer dcancel()
			c, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
			if kill {
				if err == nil {
					c.CloseNow()
					t.Fatal("kill switch: the open did not wait for the upstream")
				}
				return
			}
			if err != nil {
				t.Fatalf("idle open: %v", err)
			}
			t.Cleanup(func() { c.CloseNow() })
			time.Sleep(100 * time.Millisecond)
			if n := f.opens[path].Load(); n != 0 {
				t.Fatalf("upstream dialed while idle: %d", n)
			}
			idle.Store(false)
			close(up)
			waitN(t, "open upstreams", f.open[path], 1)
			f.send(t, path, `{"line":"l1","source":"api"}`)
			rctx, rcancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer rcancel()
			_, b, err := c.Read(rctx)
			if err != nil || string(b) != `{"line":"l1","source":"api"}` {
				t.Fatalf("after the wake: %q %v", b, err)
			}
		})
	}
}
