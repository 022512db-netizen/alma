package teamws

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

// rig is a hub in front of a fake Node /ws/team that sends its status
// frame, then whatever the test pushes.
type rig struct {
	hub      *Hub
	srv      *httptest.Server
	idle     atomic.Bool
	ready    chan struct{}
	push     chan []byte
	nodeHdr  chan http.Header
	nodeGone chan struct{}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	g := &rig{ready: make(chan struct{}), push: make(chan []byte, 8), nodeHdr: make(chan http.Header, 4), nodeGone: make(chan struct{}, 4)}
	g.idle.Store(true)
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		g.nodeHdr <- r.Header
		ctx := c.CloseRead(context.Background())
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"type":"team_status","data":{"node":true},"timestamp":"x","team":true}`))
		for {
			select {
			case b := <-g.push:
				if string(b) == "close" {
					c.Close(4321, "node says bye")
					return
				}
				_ = c.Write(ctx, websocket.MessageText, b)
			case <-ctx.Done():
				g.nodeGone <- struct{}{}
				return
			}
		}
	}))
	t.Cleanup(node.Close)
	g.hub = New(Config{
		Idle: func(r *http.Request) bool { return g.idle.Load() },
		NodeReady: func(ctx context.Context) error {
			select {
			case <-g.ready:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
		Dial: func(ctx context.Context, h http.Header) (*websocket.Conn, error) {
			c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(node.URL, "http")+Path, &websocket.DialOptions{HTTPHeader: h})
			return c, err
		},
		Revoked: func(r *http.Request) bool { return r.Header.Get("X-Alma-Device") == "revoked-device" },
	})
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.hub.TryServe(w, r) {
			http.Error(w, "proxied", http.StatusTeapot)
		}
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *rig) dial(t *testing.T, h http.Header) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(g.srv.URL, "http")+Path, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func read(t *testing.T, c *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestG23TeamWSIdle(t *testing.T) {
	g := newRig(t)
	c := g.dial(t, http.Header{"X-Alma-Client": {"desktop"}})
	first := read(t, c)
	want := `{"type":"team_status","data":{"joined":false,"hostUrl":null,"memberId":null,"name":null,"email":null,"avatar":null,"teamName":null,"state":"idle","lastError":null},"timestamp":"`
	if !strings.HasPrefix(first, want) || !strings.HasSuffix(first, `Z","team":true}`) {
		t.Fatalf("connect frame %s", first)
	}
	// Not attached yet: a handover waits.
	actx, acancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	g.hub.AwaitHandover(actx)
	waited := actx.Err()
	acancel()
	if waited == nil {
		t.Fatalf("AwaitHandover returned before the socket reached Node")
	}
	close(g.ready)
	if h := <-g.nodeHdr; h.Get("X-Alma-Client") != "desktop" {
		t.Fatalf("Node's dial lost the client's headers: %v", h)
	}
	actx, acancel = context.WithTimeout(context.Background(), 5*time.Second)
	g.hub.AwaitHandover(actx)
	if actx.Err() != nil {
		t.Fatalf("AwaitHandover did not return once attached")
	}
	acancel()
	g.push <- []byte(`{"type":"team_channels_changed","team":true}`)
	if got := read(t, c); got != `{"type":"team_channels_changed","team":true}` {
		t.Fatalf("relayed %s (Node's status frame must be dropped)", got)
	}
	// Node closes: the client gets its code.
	g.push <- []byte("close")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := c.Read(ctx)
	if websocket.CloseStatus(err) != 4321 {
		t.Fatalf("close: %v", err)
	}
}

func TestG23TeamWSClientGoes(t *testing.T) {
	g := newRig(t)
	c := g.dial(t, nil)
	read(t, c)
	close(g.ready)
	<-g.nodeHdr
	c.Close(websocket.StatusNormalClosure, "")
	select {
	case <-g.nodeGone:
	case <-time.After(5 * time.Second):
		t.Fatal("Node's socket stayed open after the client left")
	}
}

func TestG23TeamWSGoneBeforeNode(t *testing.T) {
	g := newRig(t)
	c := g.dial(t, nil)
	read(t, c)
	c.Close(websocket.StatusNormalClosure, "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	g.hub.AwaitHandover(ctx) // the socket left: nothing to wait for
	if ctx.Err() != nil {
		t.Fatal("AwaitHandover waited for a socket that left")
	}
	close(g.ready)
	select {
	case <-g.nodeHdr:
		t.Fatal("dialed Node for a socket that left")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestG23TeamWSNotIdleAndRevoked(t *testing.T) {
	g := newRig(t)
	g.idle.Store(false)
	_, resp, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(g.srv.URL, "http")+Path, nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusTeapot {
		t.Fatalf("not idle: the socket was not left to the proxy (%v)", err)
	}
	g.idle.Store(true)
	c := g.dial(t, http.Header{"X-Alma-Device": {"revoked-device"}})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != 4403 {
		t.Fatalf("revoked: %v", err)
	}
}
