// Package teamws serves /ws/team while the lazy Node child is idle (G23).
//
// Node's /ws/team (server.ts, the connection handler) adds the socket to
// teamSubscribers and sends it one frame, its TeamClient's status:
//
//	{type: 'team_status', data: teamClient.status(), timestamp, team: true}
//
// then only broadcasts (team channel events, status changes); it reads
// nothing the client sends. A server hosting no team and a member of none
// has nothing to broadcast until Node runs, and its status is the one a
// fresh TeamClient answers ({joined: false, …, state: 'idle', lastError:
// null}). So while Node is idle Go accepts the socket, sends that frame,
// and once Node is up dials Node's /ws/team for it: Node's own first frame
// (the same status) is dropped, and everything after it is relayed. A
// request that reaches the just-woken Node first waits for that
// (AwaitHandover), as for the other sockets Go took while Node was idle.
//
// Everything else (Node running, a membership or a hosted team, a phone's
// socket, whose removal Node closes) goes to Node through the proxy, as
// before. ALMA_NODE_GEN_LAZY_TEAMWS=1 does that always.
package teamws

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Path is the endpoint (Node matches the URL's pathname).
const Path = "/ws/team"

// attachWait bounds AwaitHandover.
const attachWait = 30 * time.Second

// Config is what the hub needs from the server.
type Config struct {
	// Idle reports a socket Go takes while Node is idle (false: Node's).
	Idle func(r *http.Request) bool
	// NodeReady waits for the Node child without asking for it.
	NodeReady func(ctx context.Context) error
	// Dial dials Node's /ws/team with the client's headers.
	Dial    func(ctx context.Context, h http.Header) (*websocket.Conn, error)
	Revoked func(r *http.Request) bool
	Logf    func(format string, args ...any)
}

// Hub holds the sockets Go took while Node was idle until Node has them.
type Hub struct {
	cfg     Config
	mu      sync.Mutex
	pending map[*websocket.Conn]chan struct{} // closed once attached or gone
}

// New returns a hub.
func New(cfg Config) *Hub {
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	return &Hub{cfg: cfg, pending: map[*websocket.Conn]chan struct{}{}}
}

// IdleStatus is a fresh TeamClient's status() with no membership.
func IdleStatus() *jsonx.Object {
	o := jsonx.NewObject()
	for _, k := range []string{"joined", "hostUrl", "memberId", "name", "email", "avatar", "teamName", "state", "lastError"} {
		o.Set(k, nil)
	}
	o.Set("joined", false)
	o.Set("state", "idle")
	return o
}

// StatusFrame is the connection handler's team_status frame.
func StatusFrame(status any, now time.Time) []byte {
	m := jsonx.NewObject()
	m.Set("type", "team_status")
	m.Set("data", status)
	m.Set("timestamp", now.UTC().Format("2006-01-02T15:04:05.000Z"))
	m.Set("team", true)
	return jsonx.Marshal(m)
}

// TryServe serves r while Node is idle; false = not taken (the caller
// proxies it to Node).
func (h *Hub) TryServe(w http.ResponseWriter, r *http.Request) bool {
	if h.cfg.Idle == nil || !h.cfg.Idle(r) {
		return false
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return true
	}
	if h.cfg.Revoked != nil && h.cfg.Revoked(r) {
		conn.Close(4403, "device_revoked")
		return true
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	h.mu.Lock()
	h.pending[conn] = done
	h.mu.Unlock()
	finish := func() {
		h.mu.Lock()
		if h.pending[conn] == done {
			delete(h.pending, conn)
			close(done)
		}
		h.mu.Unlock()
	}
	wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
	err = conn.Write(wctx, websocket.MessageText, StatusFrame(IdleStatus(), time.Now()))
	wcancel()
	if err != nil {
		finish()
		cancel()
		conn.CloseNow()
		return true
	}
	// Node reads nothing on this socket: the client's frames are dropped,
	// and its close ends the wait for Node.
	go func() {
		defer cancel()
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()
	go h.attachLater(ctx, cancel, conn, r.Header.Clone(), finish)
	return true
}

// attachLater waits for Node, then relays Node's /ws/team to conn.
func (h *Hub) attachLater(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, hdr http.Header, finish func()) {
	defer finish()
	defer cancel()
	if h.cfg.NodeReady == nil || h.cfg.NodeReady(ctx) != nil {
		conn.CloseNow()
		return
	}
	dctx, dcancel := context.WithTimeout(ctx, 15*time.Second)
	up, err := h.cfg.Dial(dctx, hdr)
	var first []byte
	if err == nil {
		up.SetReadLimit(-1)
		_, first, err = up.Read(dctx) // Node's status frame: the client has Go's
	}
	dcancel()
	if err != nil {
		if up != nil {
			up.CloseNow()
		}
		if ctx.Err() == nil {
			h.cfg.Logf("team ws: Node's /ws/team unavailable: %v", err)
			// As if Node had gone: the app dials again, now through Node.
			conn.Close(websocket.StatusServiceRestart, "server restarting")
		}
		return
	}
	if v, perr := jsonx.Parse(first); perr != nil || !isStatus(v) {
		if err := conn.Write(ctx, websocket.MessageText, first); err != nil {
			up.CloseNow()
			return
		}
	}
	finish()
	go func() {
		<-ctx.Done() // the client went
		up.Close(websocket.StatusNormalClosure, "")
	}()
	for {
		typ, data, err := up.Read(context.Background())
		if err != nil {
			var ce websocket.CloseError
			if errors.As(err, &ce) && ce.Code != websocket.StatusNoStatusRcvd && ce.Code != websocket.StatusAbnormalClosure {
				conn.Close(ce.Code, ce.Reason) // Node's own close
			} else {
				conn.Close(websocket.StatusServiceRestart, "server restarting")
			}
			return
		}
		if err := conn.Write(ctx, typ, data); err != nil {
			return
		}
	}
}

func isStatus(v any) bool {
	o, ok := jsonx.AsObject(v)
	return ok && o.Val("type") == "team_status"
}

// AwaitHandover waits until every socket Go took while Node was idle has
// Node's (or is gone), for a request about to reach the just-woken Node.
func (h *Hub) AwaitHandover(ctx context.Context) {
	if h == nil {
		return
	}
	h.mu.Lock()
	var waits []chan struct{}
	for _, d := range h.pending {
		waits = append(waits, d)
	}
	h.mu.Unlock()
	if len(waits) == 0 {
		return
	}
	t := time.NewTimer(attachWait)
	defer t.Stop()
	for _, d := range waits {
		select {
		case <-d:
		case <-t.C:
			h.cfg.Logf("team ws: a socket did not reach Node in %s", attachWait)
			return
		case <-ctx.Done():
			return
		}
	}
}
