package terminal

import (
	"context"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// WS serves /ws/terminal/<session id> (the Node server's terminal branch
// of its connection handler).
type WS struct {
	M         *Manager
	WaitReady func(ctx context.Context) error
	// Revoked is mobilePush.isRevoked for the x-alma-device header.
	Revoked func(r *http.Request) bool
	// IsPhone is isPhoneRequest: a phone's socket is closed when a paired
	// phone is removed.
	IsPhone func(r *http.Request) bool
}

// Pathname is `new URL(req.url, base).pathname` for the request target:
// backslashes are slashes, dot segments resolve, and what the WHATWG path
// percent-encode set holds is encoded. The Node server matched the
// terminal socket on it.
func Pathname(requestURI string) string {
	raw := requestURI
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	raw = strings.ReplaceAll(raw, `\`, "/")
	raw = strings.TrimPrefix(raw, "/")
	segs := strings.Split(raw, "/")
	var out []string
	for i, seg := range segs {
		last := i == len(segs)-1
		switch strings.ToLower(seg) {
		case ".", "%2e":
			if last {
				out = append(out, "")
			}
			continue
		case "..", ".%2e", "%2e.", "%2e%2e":
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			if last {
				out = append(out, "")
			}
			continue
		}
		out = append(out, encodePathSeg(seg))
	}
	return "/" + strings.Join(out, "/")
}

func encodePathSeg(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= 0x20 || c >= 0x7f || strings.IndexByte("\"#<>?`{}", c) >= 0 {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// IsTerminalSocket reports whether a WebSocket request is the Node
// server's terminal socket.
func IsTerminalSocket(r *http.Request) bool {
	return strings.HasPrefix(Pathname(r.RequestURI), WSPrefix)
}

func (h *WS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	err := h.WaitReady(ctx)
	cancel()
	if err != nil {
		if r.Context().Err() == nil {
			http.Error(w, "Alma server is starting", http.StatusServiceUnavailable)
		}
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	conn.SetReadLimit(100 << 20)
	c := newWSClient(conn)
	if h.Revoked != nil && h.Revoked(r) {
		c.closeAfterQueued(4403, "device_revoked")
		c.wait()
		return
	}
	m := h.M
	if h.IsPhone != nil && h.IsPhone(r) {
		m.addPhone(c)
		defer m.dropPhone(c)
	}
	path := Pathname(r.RequestURI)
	sessionID := strings.Replace(path, WSPrefix, "", 1)
	if !m.attach(sessionID, c) {
		c.send([]byte(`{"type":"error","error":"Terminal session not found"}`))
		c.closeAfterQueued(websocket.StatusNoStatusRcvd, "")
		c.wait()
		return
	}
	log.Printf("Terminal client connected to session %s", sessionID)
	for {
		_, data, err := conn.Read(context.Background())
		if err != nil {
			break
		}
		h.message(sessionID, c, data)
	}
	c.closeAfterQueued(websocket.StatusNormalClosure, "")
	m.detach(sessionID, c)
	log.Printf("Terminal client disconnected from session %s", sessionID)
	c.wait()
}

// message is the socket's 'message' handler: JSON {type:'input', data} or
// {type:'resize', cols, rows}; anything else (or a throw) is ignored.
func (h *WS) message(sessionID string, c *wsClient, data []byte) {
	v, err := jsonx.Parse([]byte(jsonx.DecodeUTF8(data)))
	if err != nil {
		return
	}
	payload, ok := jsonx.AsObject(v)
	if !ok {
		return
	}
	switch payload.Val("type") {
	case "input":
		d, present := payload.Get("data")
		b, ok := writeData(d, present)
		if !ok {
			return // node-pty threw on it
		}
		h.M.write(sessionID, b)
	case "resize":
		h.M.resize(sessionID, numberOf(payload, "cols"), numberOf(payload, "rows"), c)
	}
}

// numberOf is Number(payload[key]) (undefined is NaN).
func numberOf(o *jsonx.Object, key string) float64 {
	v, ok := o.Get(key)
	if !ok {
		return nan
	}
	return jsonx.ToNumber(v)
}

// ---- the client socket ----------------------------------------------------

// wsClient is one terminal socket: frames go out in order through a
// queue, as ws.send does.
type wsClient struct {
	conn *websocket.Conn

	mu      sync.Mutex
	cond    *sync.Cond
	queue   [][]byte
	closing bool
	code    websocket.StatusCode
	reason  string
	done    chan struct{}
}

func newWSClient(conn *websocket.Conn) *wsClient {
	c := &wsClient{conn: conn, done: make(chan struct{})}
	c.cond = sync.NewCond(&c.mu)
	go c.writeLoop()
	return c
}

// send queues a frame (dropped once the socket is closing: readyState is
// no longer OPEN).
func (c *wsClient) send(b []byte) {
	c.mu.Lock()
	if !c.closing {
		c.queue = append(c.queue, b)
		c.cond.Signal()
	}
	c.mu.Unlock()
}

// closeAfterQueued is ws.close(code, reason): queued frames go first.
func (c *wsClient) closeAfterQueued(code websocket.StatusCode, reason string) {
	c.mu.Lock()
	if !c.closing {
		c.closing, c.code, c.reason = true, code, reason
		c.cond.Signal()
	}
	c.mu.Unlock()
}

func (c *wsClient) wait() { <-c.done }

func (c *wsClient) writeLoop() {
	defer close(c.done)
	for {
		c.mu.Lock()
		for len(c.queue) == 0 && !c.closing {
			c.cond.Wait()
		}
		if len(c.queue) == 0 {
			code, reason := c.code, c.reason
			c.mu.Unlock()
			_ = c.conn.Close(code, reason)
			return
		}
		b := c.queue[0]
		c.queue = c.queue[1:]
		c.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		err := c.conn.Write(ctx, websocket.MessageText, b)
		cancel()
		if err != nil {
			c.mu.Lock()
			c.closing, c.queue = true, nil
			c.mu.Unlock()
			_ = c.conn.CloseNow()
			return
		}
	}
}

// ---- phones ---------------------------------------------------------------

func (m *Manager) addPhone(c *wsClient) {
	m.mu.Lock()
	m.phones[c] = true
	m.mu.Unlock()
}

func (m *Manager) dropPhone(c *wsClient) {
	m.mu.Lock()
	delete(m.phones, c)
	m.mu.Unlock()
}

// closePhones closes every phone's terminal socket (a paired phone was
// removed: Node closes all of its phone sockets with 4001).
func (m *Manager) closePhones(code int, reason string) {
	m.mu.Lock()
	list := make([]*wsClient, 0, len(m.phones))
	for c := range m.phones {
		list = append(list, c)
	}
	m.mu.Unlock()
	for _, c := range list {
		c.closeAfterQueued(websocket.StatusCode(code), reason)
	}
}
