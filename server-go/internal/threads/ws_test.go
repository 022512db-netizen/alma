package threads

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
)

// fakeNode plays electron/server.ts handleGoThreadsBridge.
type fakeNode struct {
	t     *testing.T
	conns chan *websocket.Conn
	envs  chan envelope
}

func (n *fakeNode) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(nodebridge.SecretHeader) != "s3cret" {
		http.Error(w, "no", http.StatusForbidden)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	n.conns <- c
	for {
		_, data, err := c.Read(context.Background())
		if err != nil {
			return
		}
		var env envelope
		if json.Unmarshal(data, &env) != nil || env.Type != "__alma_go" {
			n.t.Errorf("bad envelope %s", data)
			continue
		}
		if env.Op == "open" {
			// Node answers an open with the client's snapshot at once.
			b, _ := json.Marshal(envelope{Type: "__alma_go", Op: "send", ClientID: env.ClientID, Payload: `{"type":"generating_snapshot"}`})
			_ = c.Write(context.Background(), websocket.MessageText, b)
		}
		n.envs <- env
	}
}

// send writes v as JSON; an envelope marshals with "type" first, as
// Node's JSON.stringify({type: '__alma_go', ...}) does.
func send(t *testing.T, c *websocket.Conn, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if err := c.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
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

func wantEnv(t *testing.T, n *fakeNode, op string) envelope {
	t.Helper()
	select {
	case env := <-n.envs:
		if env.Op != op {
			t.Fatalf("op = %q, want %q (%+v)", env.Op, op, env)
		}
		return env
	case <-time.After(5 * time.Second):
		t.Fatalf("no %q envelope", op)
	}
	return envelope{}
}

func TestBridgeRouting(t *testing.T) {
	node := &fakeNode{t: t, conns: make(chan *websocket.Conn, 1), envs: make(chan envelope, 16)}
	nodeSrv := httptest.NewServer(node)
	defer nodeSrv.Close()

	svc := New(func() string { return "ws" + strings.TrimPrefix(nodeSrv.URL, "http") }, "s3cret", nil, nil,
		func(r *http.Request) bool { return r.Header.Get("X-Phone") == "1" })
	reg := router.New("all")
	Register(reg, svc)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	Run(ctx, reg, svc)
	front := httptest.NewServer(svc.Channel)
	defer front.Close()

	up := <-node.conns
	dial := func(phone bool) *websocket.Conn {
		h := http.Header{}
		if phone {
			h.Set("X-Phone", "1")
		}
		c, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(front.URL, "http"), &websocket.DialOptions{HTTPHeader: h})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	// A broadcast before the client's snapshot is not the client's.
	send(t, up, map[string]any{"type": "thread_updated", "n": 0})
	// The handshake completes only once Node has the client, so a
	// broadcast sent right after it reaches the client.
	a := dial(false)
	openA := wantEnv(t, node, "open")
	if openA.Phone == nil || *openA.Phone {
		t.Fatalf("open a: phone = %v", openA.Phone)
	}
	send(t, up, map[string]any{"type": "thread_updated", "n": 1})
	if got := read(t, a); got != `{"type":"generating_snapshot"}` {
		t.Fatalf("first frame = %s", got)
	}
	if got := read(t, a); !strings.Contains(got, `"n":1`) {
		t.Fatalf("second frame = %s", got)
	}

	b := dial(true)
	openB := wantEnv(t, node, "open")
	if openB.Phone == nil || !*openB.Phone || openB.ClientID == openA.ClientID {
		t.Fatalf("open b = %+v", openB)
	}
	if got := read(t, b); got != `{"type":"generating_snapshot"}` {
		t.Fatalf("b first frame = %s", got)
	}

	// A client frame goes to Node in an envelope; Node's reply reaches
	// only that client, ahead of the next broadcast.
	if err := a.Write(context.Background(), websocket.MessageText, []byte(`{"type":"generate_response"}`)); err != nil {
		t.Fatal(err)
	}
	msg := wantEnv(t, node, "message")
	if msg.ClientID != openA.ClientID || msg.Payload != `{"type":"generate_response"}` {
		t.Fatalf("message = %+v", msg)
	}
	send(t, up, envelope{Type: "__alma_go", Op: "send", ClientID: openA.ClientID, Payload: `{"type":"error"}`})
	send(t, up, map[string]any{"type": "thread_updated", "n": 2})
	if got := read(t, a); got != `{"type":"error"}` {
		t.Fatalf("a reply = %s", got)
	}
	if got := read(t, a); !strings.Contains(got, `"n":2`) {
		t.Fatalf("a broadcast = %s", got)
	}
	if got := read(t, b); !strings.Contains(got, `"n":2`) {
		t.Fatalf("b got %s, want the broadcast only", got)
	}

	// Node closing a phone socket closes it with Node's code.
	code4001 := 4001
	send(t, up, envelope{Type: "__alma_go", Op: "close", ClientID: openB.ClientID, Code: &code4001, Reason: "removed"})
	ctxB, cancelB := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelB()
	_, _, err := b.Read(ctxB)
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != 4001 {
		t.Fatalf("b close = %v", err)
	}
	if env := wantEnv(t, node, "close"); env.ClientID != openB.ClientID {
		t.Fatalf("close = %+v", env)
	}

	// The client leaving tells Node.
	a.Close(websocket.StatusNormalClosure, "")
	if env := wantEnv(t, node, "close"); env.ClientID != openA.ClientID {
		t.Fatalf("close = %+v", env)
	}

	// The bridge dropping closes every client so it reconnects.
	c := dial(false)
	wantEnv(t, node, "open")
	read(t, c) // its snapshot
	up.Close(websocket.StatusGoingAway, "")
	ctxC, cancelC := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelC()
	if _, _, err := c.Read(ctxC); err == nil {
		t.Fatal("client still open after the bridge dropped")
	}
}

func TestOpenFailsWhenNodeNeverAnswers(t *testing.T) {
	mute := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		for {
			if _, _, err := c.Read(context.Background()); err != nil {
				return
			}
		}
	}))
	defer mute.Close()
	old := openTimeout
	openTimeout = 300 * time.Millisecond
	defer func() { openTimeout = old }()

	svc := New(func() string { return "ws" + strings.TrimPrefix(mute.URL, "http") }, "s3cret", nil, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Channel.RunUpstream(ctx)
	front := httptest.NewServer(svc.Channel)
	defer front.Close()
	_, resp, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(front.URL, "http"), nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("dial = %v %v, want 503", resp, err)
	}
	if n := svc.Channel.Clients(); n != 0 {
		t.Fatalf("%d clients left", n)
	}
}
