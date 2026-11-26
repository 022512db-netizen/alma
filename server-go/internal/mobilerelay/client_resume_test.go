package mobilerelay

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/relaye2e"
)

// legRouter is the relay side of one agent link with several phones on it:
// binary frames go to their phone's session, JSON frames to json.
type legRouter struct {
	a      *agentSide
	mu     sync.Mutex
	phones map[string]*rphone
	json   chan *jsonx.Object
}

// rphone is a phone whose tunnel may move to another agent link.
type rphone struct {
	id     string
	s      *relaye2e.Session
	frames chan *jsonx.Object
	errs   chan string
	mu     sync.Mutex
	a      *agentSide
	drop   int // sealed frames to lose on the way
	// synced: a `sync` came (and was answered) while reading a response;
	// it may come between a resumed response's head and its body, which
	// waited for credit.
	synced bool
}

func route(a *agentSide) *legRouter {
	r := &legRouter{a: a, phones: map[string]*rphone{}, json: make(chan *jsonx.Object, 256)}
	dispatch := func(m relayMsg) {
		if m.text {
			v, _ := jsonx.Parse(m.data)
			if o, _ := jsonx.AsObject(v); o != nil {
				r.json <- o
			}
			return
		}
		if len(m.data) < 2 || len(m.data) < 2+int(m.data[1]) {
			return
		}
		r.mu.Lock()
		p := r.phones[string(m.data[2:2+m.data[1]])]
		r.mu.Unlock()
		if p != nil {
			p.s.OnMessage(m.data[2+m.data[1]:], m.data[0] == binWText)
		}
	}
	go func() {
		for {
			select {
			case m := <-a.msgs:
				dispatch(m)
			case <-a.closed:
				for {
					select {
					case m := <-a.msgs:
						dispatch(m)
					default:
						return
					}
				}
			}
		}
	}()
	return r
}

func (r *legRouter) next(t *testing.T, typ string) *jsonx.Object {
	t.Helper()
	for {
		select {
		case o := <-r.json:
			if o.Val("t") == typ {
				return o
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %s from the agent", typ)
		}
	}
}

// adopt moves phone p's tunnel to this link.
func (r *legRouter) adopt(p *rphone) {
	p.mu.Lock()
	p.a = r.a
	p.mu.Unlock()
	r.mu.Lock()
	r.phones[p.id] = p
	r.mu.Unlock()
}

func (r *legRouter) open(t *testing.T, id, code string, strict bool) *rphone {
	t.Helper()
	p := &rphone{id: id, frames: make(chan *jsonx.Object, 256), errs: make(chan string, 8)}
	r.adopt(p)
	r.a.sendJSON(t, "t", "wopen", "id", id, "path", E2ETunnelPath)
	if got := r.next(t, "wopened"); got.Val("id") != id {
		t.Fatalf("wopened %s", jsonx.Marshal(got))
	}
	ready := make(chan struct{})
	p.s = relaye2e.NewSession(relaye2e.Options{
		Role: relaye2e.Initiator, Code: code, StreamedBodies: true, ResponseWindow: true, StrictOrder: strict,
		Send: func(data []byte, text bool) {
			p.mu.Lock()
			a := p.a
			lost := !text && p.drop > 0
			if lost {
				p.drop--
			}
			p.mu.Unlock()
			if lost {
				return
			}
			kind := byte(binWBin)
			if text {
				kind = binWText
			}
			b := append([]byte{kind, byte(len(id))}, id...)
			_ = a.ws.Write(context.Background(), websocket.MessageBinary, append(b, data...))
		},
		OnReady: func() { close(ready) },
		OnFrame: func(f *jsonx.Object) { p.frames <- f },
		OnError: func(msg string) { p.errs <- msg },
	})
	if err := p.s.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("handshake never finished")
	}
	return p
}

func (p *rphone) next(t *testing.T) *jsonx.Object {
	t.Helper()
	select {
	case f := <-p.frames:
		return f
	case e := <-p.errs:
		t.Fatalf("phone %s: %s", p.id, e)
	case <-time.After(5 * time.Second):
		t.Fatalf("phone %s: no frame", p.id)
	}
	return nil
}

// get runs a request through p's tunnel and returns the body.
func (p *rphone) get(t *testing.T, id, path string) string {
	t.Helper()
	p.s.SendFrame(frameOf("t", "hreq", "id", id, "method", "GET", "path", path, "headers", jsonx.NewObject()))
	return p.response(t)
}

func (p *rphone) response(t *testing.T) string {
	t.Helper()
	var body strings.Builder
	for {
		f := p.next(t)
		switch f.Val("t") {
		case "hres":
		case "hchunk":
			b, _ := f.Val("b").([]byte)
			body.Write(b)
			p.s.SendFrame(frameOf("t", "hrack", "n", float64(len(b))))
		case "hend":
			return body.String()
		case "sync":
			p.synced = true
			p.s.SendFrame(frameOf("t", "synced"))
		default:
			t.Fatalf("phone %s: %s", p.id, jsonx.Marshal(f))
		}
	}
}

func (c *Client) parkedIDs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var ids []string
	for id := range c.parked {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (c *Client) parkedBytes(id string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if leg := c.parked[id]; leg != nil {
		return leg.bytes
	}
	return -1
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func idsOf(v any) string {
	arr, _ := v.([]any)
	var ids []string
	for _, x := range arr {
		s, _ := x.(string)
		ids = append(ids, s)
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

func TestClientResumesPhoneTunnelsAlone(t *testing.T) {
	defer func(d time.Duration) { syncTimeout = d }(syncTimeout)
	syncTimeout = 300 * time.Millisecond
	arrived, release := make(chan struct{}, 1), make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "hi") })
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		<-release
		_, _ = io.WriteString(w, "late")
	})
	local := httptest.NewServer(mux)
	t.Cleanup(local.Close)

	relay := newMockRelay(t)
	tm := fastTiming
	tm.parkFor = 5 * time.Second
	c := startClient(t, ClientConfig{ServerURL: relay.srv.URL, ConnectCode: "code", E2E: true,
		LocalAddr: strings.TrimPrefix(local.URL, "http://")}, tm)
	r1 := route(relay.accept(t))
	if reg := r1.next(t, "register"); idsOf(reg.Val("resume")) != "" || !reg.Has("resume") {
		t.Fatalf("register %s", jsonx.Marshal(reg))
	}
	r1.a.sendJSON(t, "t", "registered", "proto", 3.0, "window", float64(1<<20))
	waitState(t, c, "connected")
	p1 := r1.open(t, "tun1", "code", true)
	p2 := r1.open(t, "tun2", "code", true)
	r1.open(t, "old", "code", false) // a phone without strict order
	if got := p1.get(t, "0", "/hello"); got != "hi" {
		t.Fatalf("body %q", got)
	}

	// The link drops (no close frame) while p1 waits for a response.
	p1.s.SendFrame(frameOf("t", "hreq", "id", "1", "method", "GET", "path", "/slow", "headers", jsonx.NewObject()))
	<-arrived
	_ = r1.a.ws.CloseNow()
	waitFor(t, "parked tunnels", func() bool { return strings.Join(c.parkedIDs(), ",") == "tun1,tun2" })
	r2 := route(relay.accept(t))
	if reg := r2.next(t, "register"); idsOf(reg.Val("resume")) != "tun1,tun2" {
		t.Fatalf("register %s", jsonx.Marshal(reg))
	}
	// The response is ready before the relay answers: it waits, queued.
	close(release)
	waitFor(t, "queued response", func() bool { return c.parkedBytes("tun1") > 0 })

	// The relay kept tun1 (tun2's phone left meanwhile).
	r2.adopt(p1)
	r2.a.sendJSON(t, "t", "registered", "proto", 3.0, "window", float64(1<<20), "resumed", []any{"tun1"})
	if got := p1.response(t); got != "late" {
		t.Fatalf("queued body %q", got)
	}
	if !p1.synced {
		if f := p1.next(t); f.Val("t") != "sync" {
			t.Fatalf("want sync, got %s", jsonx.Marshal(f))
		}
		p1.s.SendFrame(frameOf("t", "synced"))
	}
	if got := p1.get(t, "2", "/hello"); got != "hi" {
		t.Fatalf("after resume %q", got)
	}
	if n := c.Status().ActiveTunnels; n != 1 || len(c.parkedIDs()) != 0 {
		t.Fatalf("tunnels %d, parked %v", n, c.parkedIDs())
	}
	_ = p2

	// A frame lost on the way ends that phone's tunnel alone.
	p4 := r2.open(t, "tun4", "code", true)
	p1.mu.Lock()
	p1.drop = 1
	p1.mu.Unlock()
	p1.s.SendFrame(frameOf("t", "hreq", "id", "3", "method", "GET", "path", "/hello", "headers", jsonx.NewObject()))
	p1.s.SendFrame(frameOf("t", "hreq", "id", "4", "method", "GET", "path", "/hello", "headers", jsonx.NewObject()))
	if w := r2.next(t, "wclose"); w.Val("id") != "tun1" || w.Val("code") != float64(brokenTunnelClose) {
		t.Fatalf("wclose %s", jsonx.Marshal(w))
	}
	if got := p4.get(t, "1", "/hello"); got != "hi" {
		t.Fatalf("other phone %q", got)
	}
	if n := c.Status().ActiveTunnels; n != 1 {
		t.Fatalf("tunnels %d", n)
	}

	// A resumed phone that never answers `sync` ends alone too.
	_ = r2.a.ws.CloseNow()
	r3 := route(relay.accept(t))
	if reg := r3.next(t, "register"); idsOf(reg.Val("resume")) != "tun4" {
		t.Fatalf("register %s", jsonx.Marshal(reg))
	}
	r3.a.sendJSON(t, "t", "registered", "proto", 3.0, "resumed", []any{"tun4"})
	if w := r3.next(t, "wclose"); w.Val("id") != "tun4" || w.Val("code") != float64(brokenTunnelClose) {
		t.Fatalf("wclose %s", jsonx.Marshal(w))
	}
}

func TestClientOlderRelayEndsParkedTunnels(t *testing.T) {
	relay := newMockRelay(t)
	local := localServer(t)
	tm := fastTiming
	tm.parkFor = 5 * time.Second
	c := startClient(t, ClientConfig{ServerURL: relay.srv.URL, ConnectCode: "code", E2E: true, LocalAddr: local}, tm)
	r1 := route(relay.accept(t))
	r1.next(t, "register")
	r1.a.sendJSON(t, "t", "registered", "proto", 3.0)
	waitState(t, c, "connected")
	r1.open(t, "tun1", "code", true)
	_ = r1.a.ws.CloseNow()
	r2 := route(relay.accept(t))
	if reg := r2.next(t, "register"); idsOf(reg.Val("resume")) != "tun1" {
		t.Fatalf("register %s", jsonx.Marshal(reg))
	}
	// alma-relay < 1.5.0: no `resumed`, its phones are gone.
	r2.a.sendJSON(t, "t", "registered", "proto", 3.0)
	waitState(t, c, "connected")
	waitFor(t, "parked tunnels to end", func() bool { return len(c.parkedIDs()) == 0 })
	if n := c.Status().ActiveTunnels; n != 0 {
		t.Fatalf("tunnels %d", n)
	}
}

func TestClientParkedTunnelsEndWhenTheLinkStaysDown(t *testing.T) {
	relay := newMockRelay(t)
	local := localServer(t)
	tm := fastTiming
	tm.parkFor = 100 * time.Millisecond
	c := startClient(t, ClientConfig{ServerURL: relay.srv.URL, ConnectCode: "code", E2E: true, LocalAddr: local}, tm)
	r1 := route(relay.accept(t))
	r1.next(t, "register")
	r1.a.sendJSON(t, "t", "registered", "proto", 3.0)
	waitState(t, c, "connected")
	r1.open(t, "tun1", "code", true)
	_ = r1.a.ws.CloseNow()
	waitFor(t, "a parked tunnel", func() bool { return len(c.parkedIDs()) == 1 })
	waitFor(t, "the parked tunnel to end", func() bool { return len(c.parkedIDs()) == 0 })
}
