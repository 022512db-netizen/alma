package chromerelay

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ServeHTTP serves /ws/browser-relay: the connection handler's
// revoked-device close, then the browser-relay branch (token check,
// handleConnection, the message and close handlers).
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.cfg.WaitReady != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		err := h.cfg.WaitReady(ctx)
		cancel()
		if err != nil {
			if r.Context().Err() == nil {
				http.Error(w, "Alma server is starting", http.StatusServiceUnavailable)
			}
			return
		}
	}
	instance, _ := queryParam(r.RequestURI, "instance")
	origin := r.Header.Get("Origin")
	if _, taken := h.taken(instance, origin); taken {
		// The user's choice, in the extension's popup, is the only thing that
		// takes Alma from a copy that has it.
		if v, _ := queryParam(r.RequestURI, "take"); v != "1" {
			http.Error(w, "Alma is working with another copy of the extension", http.StatusConflict)
			return
		}
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	conn.SetReadLimit(100 << 20)
	c := newClient(conn, h.onClientDead)
	c.origin, c.instance = origin, instance
	if h.cfg.Revoked != nil && h.cfg.Revoked(r) {
		c.closeAfterQueued(4403, "device_revoked")
		c.wait()
		return
	}
	if h.cfg.IsPhone != nil && h.cfg.IsPhone(r) {
		h.addPhone(c)
		defer h.dropPhone(c)
	}
	token, _ := queryParam(r.RequestURI, "token")
	if !h.Validate(r.Context(), token) {
		c.closeAfterQueued(4001, "Invalid token")
		c.wait()
		return
	}
	h.cfg.Logf("Chrome Relay extension connected")
	h.connect(c)
	for {
		_, data, err := conn.Read(context.Background())
		if err != nil {
			break
		}
		v, perr := jsonx.Parse([]byte(jsonx.DecodeUTF8(data)))
		if perr != nil {
			h.cfg.Logf("Chrome Relay message error: SyntaxError: %v", perr)
			continue
		}
		h.message(c, v)
	}
	c.closeAfterQueued(websocket.StatusNormalClosure, "")
	h.disconnect(c)
	h.cfg.Logf("Chrome Relay extension disconnected")
	c.wait()
}

// queryParam is new URL(req.url, base).searchParams.get(name): the first
// pair named name, '+' as a space and percent-escapes decoded (an invalid
// escape stays as it is). ok is false when there is none (get → null).
func queryParam(requestURI, name string) (string, bool) {
	q := requestURI
	i := strings.IndexByte(q, '?')
	if i < 0 {
		return "", false
	}
	q = q[i+1:]
	if j := strings.IndexByte(q, '#'); j >= 0 {
		q = q[:j]
	}
	for _, pair := range strings.Split(q, "&") {
		if pair == "" {
			continue
		}
		k, v, _ := strings.Cut(pair, "=")
		if formDecode(k) == name {
			return formDecode(v), true
		}
	}
	return "", false
}

// formDecode is application/x-www-form-urlencoded's percent-decode, then
// UTF-8 decode without BOM or fail.
func formDecode(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			b = append(b, unhex(s[i+1])<<4|unhex(s[i+2]))
			i += 2
			continue
		}
		b = append(b, c)
	}
	return jsonx.DecodeUTF8(b)
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

// ---- the extension's socket -------------------------------------------------

// client is one socket: frames go out in order through a queue, as
// ws.send does.
type client struct {
	conn   *websocket.Conn
	onDead func(*client)

	// Liveness timestamps owned by Hub.mu.
	lastActivity time.Time
	origin       string    // chrome-extension://<id>
	instance     string    // which copy of it, in which browser ("": from before 2.1)
	since        time.Time // when it connected
	version      string    // what its hello said ("": none yet, or from before 2.0)
	agent        string    // its browser's user agent
	pingSentAt   time.Time
	pingDeadline time.Time

	mu      sync.Mutex
	cond    *sync.Cond
	queue   [][]byte
	closing bool
	code    websocket.StatusCode
	reason  string
	done    chan struct{}
}

func newClient(conn *websocket.Conn, onDead func(*client)) *client {
	c := &client{conn: conn, onDead: onDead, done: make(chan struct{})}
	c.cond = sync.NewCond(&c.mu)
	go c.writeLoop()
	return c
}

// open is readyState === OPEN.
func (c *client) open() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closing
}

// send queues a frame and reports whether the socket was open.
func (c *client) send(b []byte) bool {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return false
	}
	c.queue = append(c.queue, b)
	c.cond.Signal()
	c.mu.Unlock()
	return true
}

// closeAfterQueued is ws.close(code, reason): queued frames go first.
func (c *client) closeAfterQueued(code websocket.StatusCode, reason string) {
	c.mu.Lock()
	if !c.closing {
		c.closing, c.code, c.reason = true, code, reason
		c.cond.Signal()
	}
	c.mu.Unlock()
}

// abort tears down a dead or half-open socket immediately without waiting on a
// close handshake that may never finish.
func (c *client) abort() {
	c.mu.Lock()
	c.closing = true
	c.queue = nil
	c.cond.Signal()
	c.mu.Unlock()
	_ = c.conn.CloseNow()
}

func (c *client) wait() { <-c.done }

const writeFrameTimeout = 10 * time.Second

func (c *client) writeLoop() {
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
		ctx, cancel := context.WithTimeout(context.Background(), writeFrameTimeout)
		err := c.conn.Write(ctx, websocket.MessageText, b)
		cancel()
		if err != nil {
			c.mu.Lock()
			c.closing, c.queue = true, nil
			c.mu.Unlock()
			_ = c.conn.CloseNow()
			if c.onDead != nil {
				c.onDead(c)
			}
			return
		}
	}
}
