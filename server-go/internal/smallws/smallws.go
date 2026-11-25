// Package smallws serves the small broadcast channels (G9): /ws/memory,
// /ws/skills, /ws/mcp-resources and /ws/debug-sse.
//
// The first three are wshub channels with an upstream to Node's endpoint of
// the same name: the events Go produces (skill writes, MCP resource
// notifications, the memory rebuild and sleep cycle) are broadcast here
// directly, and the ones Node still produces (a skill extracted at the end
// of a Node turn, inject-test-message, the local embedding model download,
// Node's own routes) reach the clients through the upstream.
//
// /ws/debug-sse is a channel whose upstream is dialed only while it has a
// client: Node starts its debug file log (sse-debug.log) and the per-delta
// lines when its first listener comes, and stops them with the last, so a
// permanent upstream would keep them on. Its lines (the Go turns' raw SSE
// lines included, which Go hands Node for that log) come through Node.
//
// ALMA_NODE_GEN_SMALL_WS=1 (or ALMA_NODE_GEN_OWNER=1) leaves the four
// endpoints to Node, through the proxy, and Go's producers tell Node again.
package smallws

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/wshub"
)

// Group is the route group of the four endpoints.
const Group = "small-ws"

// Enabled reports whether Go serves the endpoints (the kill switch is off).
func Enabled() bool {
	return os.Getenv("ALMA_NODE_GEN_SMALL_WS") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1"
}

// Frame is Node's broadcast frame: JSON.stringify({type, data, timestamp:
// new Date().toISOString()}).
func Frame(typ string, data any, now time.Time) []byte {
	m := jsonx.NewObject()
	m.Set("type", typ)
	m.Set("data", data)
	m.Set("timestamp", now.UTC().Format("2006-01-02T15:04:05.000Z"))
	return jsonx.Marshal(m)
}

// Hubs are the channels. A nil *Hubs (or one not Owned) broadcasts nothing:
// the producers then go through Node as before.
type Hubs struct {
	Memory, Skills, MCP *wshub.Channel
	Debug               *Debug
	owned               bool
}

// Config is what the channels need from the server.
type Config struct {
	// Addr is the Node child's host:port.
	Addr      func() string
	WaitReady func(ctx context.Context) error
	Admit     func(c *wshub.Client) bool
	// Idle (G19): no Node child yet; a client is taken without waiting for
	// the upstream, which Node's broadcasts arrive on once it starts.
	Idle func() bool
}

// Register creates the channels and, when the group is on and the kill
// switch off, routes the endpoints to them. It returns nil otherwise.
func Register(r *router.Registry, cfg Config) *Hubs {
	if !r.Enabled(Group) || !Enabled() {
		return nil
	}
	ch := func(name string) *wshub.Channel {
		path := "/ws/" + name
		return &wshub.Channel{
			Name:      name,
			Upstream:  func() string { return "ws://" + cfg.Addr() + path },
			WaitReady: cfg.WaitReady,
			Admit:     cfg.Admit,
			Idle:      cfg.Idle,
		}
	}
	h := &Hubs{Memory: ch("memory"), Skills: ch("skills"), MCP: ch("mcp-resources"), owned: true}
	h.Debug = &Debug{Upstream: func() string { return "ws://" + cfg.Addr() + "/ws/debug-sse" }, WaitReady: cfg.WaitReady}
	if os.Getenv("ALMA_NODE_GEN_LAZY_DEBUGSSE") != "1" {
		h.Debug.Idle = cfg.Idle
	}
	h.Debug.ch = &wshub.Channel{
		Name:          "debug-sse",
		Admit:         cfg.Admit,
		OnClientOpen:  h.Debug.open,
		OnClientClose: h.Debug.close,
	}
	r.HandleWS("/ws/memory", Group, h.Memory)
	r.HandleWS("/ws/skills", Group, h.Skills)
	r.HandleWS("/ws/mcp-resources", Group, h.MCP)
	r.HandleWS("/ws/debug-sse", Group, h.Debug.ch)
	return h
}

// Owned reports whether Go broadcasts on the channels.
func (h *Hubs) Owned() bool { return h != nil && h.owned }

// Run keeps the three upstreams until ctx ends.
func (h *Hubs) Run(ctx context.Context) {
	if !h.Owned() {
		return
	}
	go h.Memory.RunUpstream(ctx)
	go h.Skills.RunUpstream(ctx)
	go h.MCP.RunUpstream(ctx)
	h.Debug.mu.Lock()
	h.Debug.ctx = ctx
	h.Debug.mu.Unlock()
}

// MemoryEvent broadcasts on /ws/memory (broadcastToClients).
func (h *Hubs) MemoryEvent(typ string, data any) {
	h.Memory.Broadcast(Frame(typ, data, time.Now()), nil)
}

// SkillsEvent broadcasts on /ws/skills (broadcastSkillsSync).
func (h *Hubs) SkillsEvent(typ string, data any) {
	h.Skills.Broadcast(Frame(typ, data, time.Now()), nil)
}

// MCPEvent broadcasts an MCP client event on /ws/mcp-resources, named as
// Node's listeners name it.
func (h *Hubs) MCPEvent(typ string, data any) {
	switch typ {
	case "resources_changed":
		typ = "resources_list_changed"
	case "resource_updated":
	default:
		return
	}
	h.MCP.Broadcast(Frame(typ, data, time.Now()), nil)
}

// Debug is /ws/debug-sse: the clients' channel and an upstream held only
// while there is a client.
type Debug struct {
	Upstream  func() string
	WaitReady func(ctx context.Context) error
	// Idle (G19/G23): no Node child yet. A client is taken at once, as
	// Node's endpoint takes it: an idle Node has no line to send, and the
	// upstream is dialed once the child is up (WaitReady is passive, so
	// the panel never starts Node). Kill switch
	// ALMA_NODE_GEN_LAZY_DEBUGSSE=1: the client waits for the upstream,
	// up to upstreamWait, as before.
	Idle func() bool

	ch     *wshub.Channel
	ctx    context.Context // the server's, set by Run
	mu     sync.Mutex
	n      int
	cancel context.CancelFunc
	ready  chan struct{} // closed once the current upstream is connected
}

// upstreamWait is how long a new client waits for the upstream (Node's
// endpoint answers at once once Node is up).
const upstreamWait = 30 * time.Second

func (d *Debug) open(c *wshub.Client) error {
	d.mu.Lock()
	d.n++
	if d.cancel == nil {
		base := d.ctx
		if base == nil {
			base = context.Background()
		}
		ctx, cancel := context.WithCancel(base)
		d.cancel = cancel
		d.ready = make(chan struct{})
		go d.run(ctx, d.ready)
	}
	ready := d.ready
	d.mu.Unlock()
	if d.Idle != nil && d.Idle() {
		return nil
	}
	// Like the other channels, the client is in once the upstream is, so a
	// line Node sends after the open reaches it.
	t := time.NewTimer(upstreamWait)
	defer t.Stop()
	select {
	case <-ready:
		return nil
	case <-t.C:
		return errors.New("debug-sse upstream not connected")
	case <-c.Request.Context().Done():
		return c.Request.Context().Err()
	}
}

func (d *Debug) close(*wshub.Client) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.n--
	if d.n == 0 && d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
}

// run dials Node's /ws/debug-sse (again after a drop) and broadcasts what
// it sends, until ctx ends.
func (d *Debug) run(ctx context.Context, ready chan struct{}) {
	once := sync.Once{}
	backoff := 100 * time.Millisecond
	for ctx.Err() == nil {
		if d.WaitReady != nil && d.WaitReady(ctx) != nil {
			return
		}
		dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		conn, _, err := websocket.Dial(dctx, d.Upstream(), &websocket.DialOptions{
			HTTPClient:      &http.Client{Transport: &http.Transport{Proxy: nil}},
			CompressionMode: websocket.CompressionDisabled,
		})
		cancel()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 2*time.Second)
			continue
		}
		backoff = 100 * time.Millisecond
		conn.SetReadLimit(-1)
		once.Do(func() { close(ready) })
		err = d.pump(ctx, conn)
		if ctx.Err() == nil {
			log.Printf("[smallws] debug-sse upstream dropped: %v", err)
		}
	}
}

func (d *Debug) pump(ctx context.Context, conn *websocket.Conn) error {
	defer conn.Close(websocket.StatusNormalClosure, "")
	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		if typ == websocket.MessageText {
			d.ch.Broadcast(data, nil)
		}
	}
}
