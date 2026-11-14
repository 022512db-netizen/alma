package discord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// --- a scripted gateway ---

type gwConn struct {
	t      *testing.T
	ws     *websocket.Conn
	path   string
	msgs   chan map[string]any
	closed chan websocket.StatusCode
}

func (c *gwConn) send(s string) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.ws.Write(ctx, websocket.MessageText, []byte(s)); err != nil {
		c.t.Fatalf("gateway write: %v", err)
	}
}

// recv is the next payload the shard sent.
func (c *gwConn) recv() map[string]any {
	c.t.Helper()
	select {
	case m := <-c.msgs:
		return m
	case <-time.After(5 * time.Second):
		c.t.Fatal("no payload from the shard")
	}
	return nil
}

// recvOp skips heartbeats until a payload with op arrives.
func (c *gwConn) recvOp(op int) map[string]any {
	c.t.Helper()
	for {
		m := c.recv()
		if int(m["op"].(float64)) == op {
			return m
		}
	}
}

func (c *gwConn) closeWith(code websocket.StatusCode) {
	c.ws.Close(code, "")
}

func (c *gwConn) waitClosed() websocket.StatusCode {
	c.t.Helper()
	select {
	case code := <-c.closed:
		return code
	case <-time.After(5 * time.Second):
		c.t.Fatal("the shard did not close")
	}
	return 0
}

type gwServer struct {
	t     *testing.T
	srv   *httptest.Server
	conns chan *gwConn
}

func newGateway(t *testing.T) *gwServer {
	g := &gwServer{t: t, conns: make(chan *gwConn, 8)}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c := &gwConn{t: t, ws: ws, path: r.URL.RequestURI(), msgs: make(chan map[string]any, 64), closed: make(chan websocket.StatusCode, 1)}
		g.conns <- c
		for {
			_, data, err := ws.Read(context.Background())
			if err != nil {
				c.closed <- websocket.CloseStatus(err)
				return
			}
			var m map[string]any
			json.Unmarshal(data, &m)
			c.msgs <- m
		}
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *gwServer) url() string { return "ws" + strings.TrimPrefix(g.srv.URL, "http") }

func (g *gwServer) accept() *gwConn {
	g.t.Helper()
	select {
	case c := <-g.conns:
		return c
	case <-time.After(5 * time.Second):
		g.t.Fatal("the shard did not connect")
	}
	return nil
}

func (g *gwServer) noConnection(d time.Duration) {
	g.t.Helper()
	select {
	case c := <-g.conns:
		g.t.Fatalf("unexpected connection %s", c.path)
	case <-time.After(d):
	}
}

// --- what Node hears ---

type nodeEvents struct {
	t    *testing.T
	ch   chan map[string]any
	gone bool
	mu   sync.Mutex
	log  []string
}

func newNode(t *testing.T) *nodeEvents {
	return &nodeEvents{t: t, ch: make(chan map[string]any, 256)}
}

func (n *nodeEvents) rt(ctx context.Context, body []byte) error {
	n.mu.Lock()
	gone := n.gone
	n.mu.Unlock()
	if gone {
		return errGone
	}
	var b struct {
		Op     string           `json:"op"`
		Events []map[string]any `json:"events"`
	}
	if err := json.Unmarshal(body, &b); err != nil || b.Op != "events" {
		n.t.Errorf("bad rt body %s", body)
	}
	for _, e := range b.Events {
		n.mu.Lock()
		n.log = append(n.log, e["t"].(string))
		n.mu.Unlock()
		n.ch <- e
	}
	return nil
}

// next skips events until one of type typ.
func (n *nodeEvents) next(typ string) map[string]any {
	n.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case e := <-n.ch:
			if e["t"] == typ {
				return e
			}
		case <-deadline:
			n.t.Fatalf("no %q event", typ)
		}
	}
}

func (n *nodeEvents) none(typ string, d time.Duration) {
	n.t.Helper()
	deadline := time.After(d)
	for {
		select {
		case e := <-n.ch:
			if e["t"] == typ {
				n.t.Fatalf("unexpected %q event: %v", typ, e)
			}
		case <-deadline:
			return
		}
	}
}

var errGone = errors.New("gone")

func newTestRuntime(t *testing.T, n *nodeEvents) *Runtime {
	rt := New(Config{
		RT: n.rt, Gone: errGone, HTTP: http.DefaultClient,
		Rand:           func() float64 { return 0 },
		ReconnectDelay: 10 * time.Millisecond,
		IdentifyWindow: 100 * time.Millisecond,
		Logf:           t.Logf,
	})
	t.Cleanup(rt.Close)
	return rt
}

func startOptsFor(g *gwServer) startOpts {
	return startOpts{
		Token:              "tok",
		Intents:            json.RawMessage(`513`),
		LargeThreshold:     json.RawMessage(`50`),
		InitialPresence:    json.RawMessage(`null`),
		IdentifyProperties: json.RawMessage(`{"browser":"@discordjs/ws 1.2.3","device":"@discordjs/ws 1.2.3","os":"darwin"}`),
		Version:            "10",
		Encoding:           "json",
		URL:                g.url(),
		ShardCount:         1,
		ShardIDs:           []int{0},
		MaxConcurrency:     1,
	}
}

const hello = `{"op":10,"d":{"heartbeat_interval":%d}}`

// ready answers an identify with READY (s=1, a resume URL on the same server).
func ready(c *gwConn, resumeURL string) {
	c.send(`{"op":0,"t":"READY","s":1,"d":{"session_id":"sess-1","resume_gateway_url":"` + resumeURL + `","user":{"id":"1"}}}`)
}

func TestShardIdentifyReadyHeartbeat(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	if err := rt.Start("b1", startOptsFor(g)); err != nil {
		t.Fatal(err)
	}
	c := g.accept()
	if c.path != "/?v=10&encoding=json" {
		t.Fatalf("connect path %q", c.path)
	}
	c.send(fmt.Sprintf(hello, 60000))
	n.next("hello")
	// Rand 0: the first beat goes out at once, beside the identify.
	got := map[int]map[string]any{}
	for len(got) < 2 {
		m := c.recv()
		got[int(m["op"].(float64))] = m
	}
	if beat, ok := got[opHeartbeat]; !ok || beat["d"] != nil {
		t.Fatalf("first beat %v, want d null", beat)
	}
	if id := got[opIdentify]; id == nil || id["d"].(map[string]any)["token"] != "tok" {
		t.Fatalf("identify %v", id)
	}
	c.send(`{"op":11}`)
	hb := n.next("heartbeat")
	if hb["latency"] == nil || hb["ackAt"] == nil {
		t.Fatalf("heartbeat event %v", hb)
	}
	ready(c, g.url()+"/resume")
	rd := n.next("ready")
	if rd["data"].(map[string]any)["session_id"] != "sess-1" {
		t.Fatalf("ready %v", rd)
	}
	d := n.next("dispatch")
	if d["data"].(map[string]any)["t"] != "READY" {
		t.Fatalf("dispatch %v", d)
	}
	if got := rt.Status("b1")["0"]; got != statusReady {
		t.Fatalf("status %d", got)
	}
}

func TestIdentifyPayloadKeyOrder(t *testing.T) {
	o := startOpts{Token: "tok", Intents: json.RawMessage(`513`), LargeThreshold: json.RawMessage(`50`),
		InitialPresence: json.RawMessage(`{"status":"online"}`), IdentifyProperties: json.RawMessage(`{"os":"darwin"}`), ShardCount: 2}
	c := &conn{s: &shard{b: &bot{opts: o}, id: 1}}
	want := `{"op":2,"d":{"token":"tok","properties":{"os":"darwin"},"intents":513,"compress":false,"shard":[1,2],"large_threshold":50,"presence":{"status":"online"}}}`
	if got := string(c.identifyPayload()); got != want {
		t.Fatalf("identify\n got %s\nwant %s", got, want)
	}
	o.InitialPresence, o.LargeThreshold = json.RawMessage(`null`), json.RawMessage(`0`)
	c.s.b.opts = o
	want = `{"op":2,"d":{"token":"tok","properties":{"os":"darwin"},"intents":513,"compress":false,"shard":[1,2]}}`
	if got := string(c.identifyPayload()); got != want {
		t.Fatalf("identify\n got %s\nwant %s", got, want)
	}
}

// connectReady drives one shard to READY and returns its connection.
func connectReady(t *testing.T, g *gwServer, n *nodeEvents, interval int) *gwConn {
	c := g.accept()
	c.send(fmt.Sprintf(hello, interval))
	c.recvOp(opIdentify)
	ready(c, g.url()+"/resume")
	n.next("ready")
	return c
}

func TestZombieConnectionResumes(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	rt.Start("b1", startOptsFor(g))
	c := connectReady(t, g, n, 50)
	c.send(`{"op":0,"t":"MESSAGE_CREATE","s":5,"d":{}}`)
	n.next("dispatch")
	// No acks: the second beat finds the first unacknowledged.
	if code := c.waitClosed(); code != 4200 {
		t.Fatalf("zombie close %d, want 4200", code)
	}
	if e := n.next("closed"); e["code"].(float64) != 4200 {
		t.Fatalf("closed %v", e)
	}
	c2 := g.accept()
	if c2.path != "/resume?v=10&encoding=json" {
		t.Fatalf("resume path %q", c2.path)
	}
	c2.send(fmt.Sprintf(hello, 60000))
	res := c2.recvOp(opResume)
	d := res["d"].(map[string]any)
	if d["session_id"] != "sess-1" || d["seq"].(float64) != 5 || d["token"] != "tok" {
		t.Fatalf("resume %v", d)
	}
	c2.send(`{"op":0,"t":"RESUMED","s":6,"d":null}`)
	n.next("resumed")
	if got := rt.Status("b1")["0"]; got != statusReady {
		t.Fatalf("status %d", got)
	}
}

func TestReconnectOpResumes(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	rt.Start("b1", startOptsFor(g))
	c := connectReady(t, g, n, 60000)
	c.send(`{"op":7,"d":null}`)
	if code := c.waitClosed(); code != 4200 {
		t.Fatalf("close %d", code)
	}
	c2 := g.accept()
	c2.send(fmt.Sprintf(hello, 60000))
	c2.recvOp(opResume)
}

func TestInvalidSessionIdentifiesAgain(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	rt.Start("b1", startOptsFor(g))
	c := connectReady(t, g, n, 60000)
	c.send(`{"op":9,"d":false}`)
	if code := c.waitClosed(); code != 1000 {
		t.Fatalf("close %d", code)
	}
	// The session is dropped: Node hears it, and the next connection goes
	// to the gateway URL and identifies.
	for {
		e := n.next("session")
		if e["info"] == nil {
			break
		}
	}
	c2 := g.accept()
	if c2.path != "/?v=10&encoding=json" {
		t.Fatalf("path %q", c2.path)
	}
	c2.send(fmt.Sprintf(hello, 60000))
	c2.recvOp(opIdentify)
}

func TestInvalidSessionResumable(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	rt.Start("b1", startOptsFor(g))
	c := connectReady(t, g, n, 60000)
	c.send(`{"op":9,"d":true}`)
	c.recvOp(opResume) // on the same connection
}

func TestCloseCodes(t *testing.T) {
	cases := []struct {
		code      websocket.StatusCode
		reconnect string // "" none, "resume", "identify"
		err       string
	}{
		{4000, "resume", ""},
		{4009, "resume", ""},
		{4003, "identify", ""},
		{4007, "identify", ""},
		{1000, "identify", ""},
		{4004, "", "Authentication failed"},
		{4014, "", "Used disallowed intents"},
		{4999, "resume", ""},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprint(tc.code), func(t *testing.T) {
			g, n := newGateway(t), newNode(t)
			rt := newTestRuntime(t, n)
			rt.Start("b1", startOptsFor(g))
			c := connectReady(t, g, n, 60000)
			c.closeWith(tc.code)
			if e := n.next("closed"); int(e["code"].(float64)) != int(tc.code) {
				t.Fatalf("closed %v", e)
			}
			if tc.err != "" {
				if e := n.next("error"); e["message"] != tc.err {
					t.Fatalf("error %v", e)
				}
				g.noConnection(200 * time.Millisecond)
				return
			}
			c2 := g.accept()
			c2.send(fmt.Sprintf(hello, 60000))
			switch tc.reconnect {
			case "resume":
				if c2.path != "/resume?v=10&encoding=json" {
					t.Fatalf("path %q", c2.path)
				}
				c2.recvOp(opResume)
			case "identify":
				if c2.path != "/?v=10&encoding=json" {
					t.Fatalf("path %q", c2.path)
				}
				c2.recvOp(opIdentify)
			}
		})
	}
}

func TestSendWaitsForReady(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	rt.Start("b1", startOptsFor(g))
	c := g.accept()
	if err := rt.Send("b1", 0, json.RawMessage(`{"op":3,"d":{"status":"online"}}`)); err != nil {
		t.Fatal(err)
	}
	c.send(fmt.Sprintf(hello, 60000))
	c.recvOp(opIdentify)
	select {
	case m := <-c.msgs:
		if int(m["op"].(float64)) == 3 {
			t.Fatal("presence sent before READY")
		}
	case <-time.After(100 * time.Millisecond):
	}
	ready(c, g.url())
	if p := c.recvOp(3); p["d"].(map[string]any)["status"] != "online" {
		t.Fatalf("presence %v", p)
	}
	if err := rt.Send("b1", 7, json.RawMessage(`{"op":3}`)); err == nil {
		t.Fatal("send to a missing shard succeeded")
	}
}

func TestSendRateLimit(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	rt.Start("b1", startOptsFor(g))
	c := connectReady(t, g, n, 60000)
	for i := 0; i < sendLimit+2; i++ {
		rt.Send("b1", 0, json.RawMessage(fmt.Sprintf(`{"op":3,"d":{"i":%d}}`, i)))
	}
	got := 0
	for {
		select {
		case m := <-c.msgs:
			if int(m["op"].(float64)) == 3 {
				got++
			}
			continue
		case <-time.After(300 * time.Millisecond):
		}
		break
	}
	// sent+1 >= 115 waits: 114 go out in the window.
	if got != sendLimit-1 {
		t.Fatalf("sent %d in the window, want %d", got, sendLimit-1)
	}
}

func TestIdentifyThrottle(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	o := startOptsFor(g)
	o.ShardCount, o.ShardIDs = 2, []int{0, 1}
	rt.Start("b1", o)
	c1, c2 := g.accept(), g.accept()
	c1.send(fmt.Sprintf(hello, 60000))
	c2.send(fmt.Sprintf(hello, 60000))
	type got struct {
		at    time.Time
		shard float64
	}
	ch := make(chan got, 2)
	for _, c := range []*gwConn{c1, c2} {
		go func(c *gwConn) {
			for m := range c.msgs {
				if int(m["op"].(float64)) == opIdentify {
					ch <- got{time.Now(), m["d"].(map[string]any)["shard"].([]any)[0].(float64)}
					return
				}
			}
		}(c)
	}
	a, b := <-ch, <-ch
	if gap := b.at.Sub(a.at); gap < 80*time.Millisecond {
		t.Fatalf("identifies %v apart, want ≥ the 100ms window", gap)
	}
	if a.shard == b.shard {
		t.Fatal("same shard twice")
	}
}

func TestDestroyClosesAndStops(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	rt.Start("b1", startOptsFor(g))
	c := connectReady(t, g, n, 60000)
	rt.Destroy("b1", 0, "")
	// The closed event reached Node before Destroy returned.
	n.next("closed")
	if code := c.waitClosed(); code != 1000 {
		t.Fatalf("close %d", code)
	}
	g.noConnection(100 * time.Millisecond)
	if rt.Running("b1") {
		t.Fatal("still running")
	}
}

func TestHelloTimeoutReconnects(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	o := startOptsFor(g)
	ms := 50.0
	o.HelloTimeout = &ms
	rt.Start("b1", o)
	c := g.accept()
	if code := c.waitClosed(); code != 1000 {
		t.Fatalf("close %d", code)
	}
	g.accept()
}

func TestNodeGoneStopsTheBot(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	n.mu.Lock()
	n.gone = true
	n.mu.Unlock()
	rt.Start("b1", startOptsFor(g))
	c := g.accept()
	c.send(fmt.Sprintf(hello, 60000))
	c.waitClosed()
	deadline := time.Now().Add(5 * time.Second)
	for rt.Running("b1") {
		if time.Now().After(deadline) {
			t.Fatal("bot kept running after Node said gone")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDispatchSequenceTracksSession(t *testing.T) {
	g, n := newGateway(t), newNode(t)
	rt := newTestRuntime(t, n)
	rt.Start("b1", startOptsFor(g))
	c := connectReady(t, g, n, 60000)
	c.send(`{"op":0,"t":"GUILD_CREATE","s":9,"d":{}}`)
	for {
		e := n.next("session")
		if info, _ := e["info"].(map[string]any); info != nil && info["sequence"].(float64) == 9 {
			break
		}
	}
	c.send(`{"op":1,"d":null}`) // Discord asks for a beat
	if b := c.recvOp(opHeartbeat); b["d"].(float64) != 9 {
		t.Fatalf("beat %v", b)
	}
}

// discord.js passes ws.version as the number 10; the start op takes it.
func TestStartOptsVersionNumber(t *testing.T) {
	var o startOpts
	if err := json.Unmarshal([]byte(`{"version":10,"encoding":"json","shardCount":1}`), &o); err != nil {
		t.Fatal(err)
	}
	if o.Version != "10" || o.Encoding != "json" {
		t.Fatalf("version %q encoding %q", o.Version, o.Encoding)
	}
}
