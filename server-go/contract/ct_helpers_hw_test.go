//go:build contract

// Helpers for the hardware/GUI-backed groups (chrome-relay, iab, ...):
// a scripted WebSocket peer that plays the Chrome extension or the native
// in-app-browser host, so the server's forwarding is exercised end to end
// without a real browser.
package contract

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// ctPeer is a WebSocket client that answers the server: handle runs for
// every JSON message received (in the reader goroutine) and may reply with
// p.send.
type ctPeer struct {
	t      *testing.T
	conn   *websocket.Conn
	mu     sync.Mutex
	msgs   []map[string]any
	closed chan struct{}
	status websocket.StatusCode
}

// peerDial connects to path (with query) and starts answering with handle
// (nil = record only). The connection is closed when the test ends.
func peerDial(t *testing.T, path string, handle func(p *ctPeer, m map[string]any)) *ctPeer {
	t.Helper()
	u := "ws" + strings.TrimPrefix(ctBase, "http") + path
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", path, err)
	}
	conn.SetReadLimit(64 << 20)
	p := &ctPeer{t: t, conn: conn, closed: make(chan struct{}), status: -1}
	go func() {
		defer close(p.closed)
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				var ce websocket.CloseError
				if errors.As(err, &ce) {
					p.mu.Lock()
					p.status = ce.Code
					p.mu.Unlock()
				}
				return
			}
			var m map[string]any
			if json.Unmarshal(data, &m) != nil {
				continue
			}
			p.mu.Lock()
			p.msgs = append(p.msgs, m)
			p.mu.Unlock()
			if handle != nil {
				handle(p, m)
			}
		}
	}()
	t.Cleanup(p.close)
	return p
}

// send writes v as JSON; errors are returned (the peer may be closed).
func (p *ctPeer) send(v any) error {
	b, _ := json.Marshal(v)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return p.conn.Write(ctx, websocket.MessageText, b)
}

// received returns the messages received so far that pred accepts.
func (p *ctPeer) received(pred func(map[string]any) bool) []map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []map[string]any
	for _, m := range p.msgs {
		if pred == nil || pred(m) {
			out = append(out, m)
		}
	}
	return out
}

// waitMsg waits for a received message pred accepts.
func (p *ctPeer) waitMsg(timeout time.Duration, what string, pred func(map[string]any) bool) map[string]any {
	p.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if ms := p.received(pred); len(ms) > 0 {
			return ms[0]
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("peer: timed out after %s waiting for %s; got %v", timeout, what, p.received(nil))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitClosed waits until the server closes the connection and returns the
// close code (-1 when it closed without one).
func (p *ctPeer) waitClosed(timeout time.Duration) (websocket.StatusCode, bool) {
	select {
	case <-p.closed:
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.status, true
	case <-time.After(timeout):
		return 0, false
	}
}

// close closes the connection from the client side and waits for the
// reader to stop.
func (p *ctPeer) close() {
	p.conn.Close(websocket.StatusNormalClosure, "")
	select {
	case <-p.closed:
	case <-time.After(5 * time.Second):
	}
}

// ctTempFile writes data to path and
// removes it when the test ends.
func ctTempFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(path) })
}

// ctPatchSettingsReset is ctPatchSettings for keys that may be absent
// before the test (ctPatchSettings restores only keys that existed): reset
// is PUT when the test ends, before ctPatchSettings' own restore.
func ctPatchSettingsReset(t *testing.T, c *ctClient, patch, reset map[string]any) map[string]any {
	t.Helper()
	out := ctPatchSettings(t, c, patch)
	t.Cleanup(func() { c.put("/api/settings", reset) })
	return out
}
