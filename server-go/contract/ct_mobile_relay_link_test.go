//go:build contract

package contract

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/relaye2e"
)

// The relay connection itself (B17: the Go server owns it when its
// mobile-relay group is on, Node otherwise). The relay is an in-process
// mock on 127.0.0.1 — relay.alma.now is never contacted — and the test
// records what crosses the wire (the register frame, the tunnelled HTTP and
// WebSocket frames, the reconnects) into a transcript that must match
// testdata/mobile-relay-link.golden.txt, recorded from Node, in every mode.

type ctRelayAgent struct {
	ws     *websocket.Conn
	th     string
	frames chan ctRelayFrame
	closed chan struct{}
	code   websocket.StatusCode
}

type ctRelayFrame struct {
	text bool
	data []byte
}

type ctMockRelay struct {
	srv    *httptest.Server
	agents chan *ctRelayAgent
}

func newCtMockRelay(t *testing.T) *ctMockRelay {
	m := &ctMockRelay{agents: make(chan *ctRelayAgent, 64)}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/agent" {
			http.NotFound(w, r)
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ws.SetReadLimit(-1)
		a := &ctRelayAgent{ws: ws, th: r.URL.Query().Get("th"), frames: make(chan ctRelayFrame, 1024), closed: make(chan struct{})}
		m.agents <- a
		for {
			typ, data, err := ws.Read(context.Background())
			if err != nil {
				a.code = websocket.CloseStatus(err)
				close(a.closed)
				return
			}
			a.frames <- ctRelayFrame{text: typ == websocket.MessageText, data: data}
		}
	}))
	t.Cleanup(m.srv.Close)
	return m
}

// accept is the next agent socket whose token hash is th (retired E2E
// codes left in the settings row dial too; they are not this pairing).
func (m *ctMockRelay) accept(t *testing.T, th string) *ctRelayAgent {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case a := <-m.agents:
			if a.th == th {
				return a
			}
		case <-deadline:
			t.Fatalf("no relay socket for th=%s", th)
		}
	}
}

func (a *ctRelayAgent) send(t *testing.T, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if err := a.ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatalf("relay write: %v", err)
	}
}

func (a *ctRelayAgent) sendBinary(t *testing.T, kind byte, id string, payload []byte) {
	t.Helper()
	b := append([]byte{kind, byte(len(id))}, id...)
	if err := a.ws.Write(context.Background(), websocket.MessageBinary, append(b, payload...)); err != nil {
		t.Fatalf("relay write: %v", err)
	}
}

// next is the next frame other than a heartbeat ping.
func (a *ctRelayAgent) next(t *testing.T) ctRelayFrame {
	t.Helper()
	for {
		select {
		case f := <-a.frames:
			if f.text && strings.Contains(string(f.data), `"t":"ping"`) {
				continue
			}
			return f
		case <-time.After(15 * time.Second):
			t.Fatalf("no frame from the desktop")
		}
	}
}

func (a *ctRelayAgent) waitClosed(t *testing.T) string {
	t.Helper()
	select {
	case <-a.closed:
		return fmt.Sprint(int(a.code))
	case <-time.After(15 * time.Second):
		t.Fatalf("relay socket not closed")
	}
	return ""
}

// ctRelayHeaderSkip are response headers that differ run to run.
var ctRelayHeaderSkip = map[string]bool{"date": true, "etag": true}

// exchange collects one tunnelled HTTP response (proto 2: hres, binary
// HCHUNK frames, hend) and renders it, acks first.
func (a *ctRelayAgent) exchange(t *testing.T, id string) string {
	t.Helper()
	var out []string
	var body []byte
	for {
		f := a.next(t)
		if !f.text {
			if f.data[0] != 1 || string(f.data[2:2+int(f.data[1])]) != id {
				t.Fatalf("binary frame %q", f.data)
			}
			body = append(body, f.data[2+int(f.data[1]):]...)
			continue
		}
		var m map[string]any
		if err := json.Unmarshal(f.data, &m); err != nil || fmt.Sprint(m["id"]) != id {
			t.Fatalf("frame %s", f.data)
		}
		switch m["t"] {
		case "hack":
			out = append(out, fmt.Sprintf("hack n=%v", m["n"]))
		case "hres":
			hs, _ := m["headers"].(map[string]any)
			var keys []string
			for k := range hs {
				if !ctRelayHeaderSkip[k] {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			var kv []string
			for _, k := range keys {
				kv = append(kv, k+"="+fmt.Sprint(hs[k]))
			}
			out = append(out, fmt.Sprintf("hres id=%s %v [%s]", must(json.Marshal(m["id"])), m["status"], strings.Join(kv, " ")))
		case "hend":
			return strings.Join(append(out, "body "+string(body), "hend"), " | ")
		default:
			return strings.Join(append(out, string(f.data)), " | ")
		}
	}
}

func ctSha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestCtMobileRelayLink(t *testing.T) {
	c := newClient(t)
	st := c.get("/api/mobile-relay/status").Want(200).Obj()
	if st["hasToken"] == true || st["enabled"] == true {
		t.Skipf("this server already has Remote Access set up (enabled=%v hasToken=%v); the test would replace it", st["enabled"], st["hasToken"])
	}
	beforeRelay, _ := c.get("/api/settings").Want(200).Obj()["mobileRelay"].(map[string]any)
	t.Cleanup(func() {
		c.post("/api/mobile-relay/disable", nil)
		c.post("/api/mobile-relay/token", map[string]any{"relayToken": ""})
		restore := map[string]any{"enabled": false, "serverUrl": "", "connectCode": ""}
		for k, v := range beforeRelay {
			if k != "registrationKey" && k != "retiredCodes" {
				restore[k] = v
			}
		}
		c.put("/api/settings", map[string]any{"mobileRelay": restore})
	})
	relay := newCtMockRelay(t)
	if !strings.HasPrefix(relay.srv.URL, "http://127.0.0.1:") {
		t.Fatalf("mock relay is not local: %s", relay.srv.URL)
	}

	var lines []string
	rec := func(k, v string) { lines = append(lines, k+": "+v) }
	state := func() map[string]any { return c.get("/api/mobile-relay/status").Want(200).Obj() }
	waitState := func(want string) map[string]any {
		t.Helper()
		var s map[string]any
		eventually(t, 15*time.Second, "relay state "+want, func() bool { s = state(); return s["state"] == want })
		return s
	}
	var name string
	register := func(a *ctRelayAgent) string {
		t.Helper()
		f := a.next(t)
		var m map[string]any
		if err := json.Unmarshal(f.data, &m); err != nil || m["t"] != "register" {
			t.Fatalf("first frame %s", f.data)
		}
		if m["tokenHash"] != a.th {
			t.Fatalf("register tokenHash %v, socket th %s", m["tokenHash"], a.th)
		}
		if name == "" {
			name, _ = m["name"].(string)
		}
		if name == "" || m["name"] != name {
			t.Fatalf("register name %v", m["name"])
		}
		s := strings.Replace(string(f.data), a.th, "TH", 1)
		return strings.Replace(s, `"name":`+string(must(json.Marshal(name))), `"name":"NAME"`, 1)
	}

	// Plaintext pairing.
	e := c.post("/api/mobile-relay/enable", map[string]any{"serverUrl": relay.srv.URL, "e2eEncryption": false}).Want(200).Obj()
	code := strings.TrimPrefix(str(e["connectUrl"]), relay.srv.URL+"/c/")
	if code == "" || code == str(e["connectUrl"]) {
		t.Fatalf("enable: %v", e)
	}
	th := ctSha256Hex(code)
	a := relay.accept(t, th)
	rec("register", register(a))
	a.send(t, map[string]any{"t": "registered", "proto": 2})
	s := waitState("connected")
	rec("connected", fmt.Sprintf("%v %v", s["lastError"], s["connectedAt"] != nil))

	// HTTP over the tunnel: a Go/Node route answering a validation error,
	// a whole body, then a streamed one.
	a.send(t, map[string]any{"t": "hreq", "id": "r1", "method": "POST", "path": "/api/mobile-relay/e2e",
		"headers": map[string]any{"content-type": "application/json"}, "b": base64.StdEncoding.EncodeToString([]byte(`{"enabled":"x"}`))})
	rec("hreq whole", a.exchange(t, "r1"))
	a.send(t, map[string]any{"t": "hreq", "id": "r2", "method": "POST", "path": "/api/mobile-relay/e2e",
		"headers": map[string]any{"content-type": "application/json"}, "stream": true})
	a.sendBinary(t, 2, "r2", []byte(`{"enabled":7}`))
	a.send(t, map[string]any{"t": "hreqend", "id": "r2"})
	rec("hreq streamed", a.exchange(t, "r2"))
	a.send(t, map[string]any{"t": "hreq", "id": "r3", "method": "get", "path": "/api/ct-relay-nope"})
	rec("hreq 404", a.exchange(t, "r3"))

	// A WebSocket through the tunnel.
	a.send(t, map[string]any{"t": "wopen", "id": "w1", "path": "/ws/settings"})
	rec("wopen", string(a.next(t).data))
	a.send(t, map[string]any{"t": "wclose", "id": "w1", "code": 1000})
	a.send(t, map[string]any{"t": "wmsg", "id": "w-gone", "s": "x"})
	rec("wmsg unknown", string(a.next(t).data))

	// Reconnect drops the socket and registers again.
	rc := c.post("/api/mobile-relay/reconnect", nil).Want(200).Obj()
	rec("reconnect", fmt.Sprint(rc["enabled"]))
	rec("reconnect closed", a.waitClosed(t))
	a = relay.accept(t, th)
	rec("register again", register(a))
	a.send(t, map[string]any{"t": "registered", "proto": 2})
	waitState("connected")

	// Another desktop took the pairing (4000): no redial until reconnect.
	_ = a.ws.Close(4000, "replaced")
	s = waitState("replaced")
	rec("replaced", fmt.Sprint(s["lastError"]))
	// route: POST /api/mobile-relay/reconnect
	c.post("/api/mobile-relay/reconnect", nil).Want(200)
	a = relay.accept(t, th)
	rec("register after replaced", register(a))
	a.send(t, map[string]any{"t": "registered", "proto": 2})
	waitState("connected")

	// The relay going away: the desktop dials again by itself.
	_ = a.ws.Close(websocket.StatusInternalError, "ct")
	a = relay.accept(t, th)
	rec("register after relay close", register(a))
	a.send(t, map[string]any{"t": "error", "message": "ct rejected"})
	s = waitState("error")
	rec("rejected", fmt.Sprint(s["lastError"]))

	// E2E: the routing token hides the code, plaintext requests are refused.
	c.post("/api/mobile-relay/e2e", map[string]any{"enabled": true}).Want(200)
	rec("e2e old closed", a.waitClosed(t))
	th = ctSha256Hex(relaye2e.DeriveRoutingToken(code))
	a = relay.accept(t, th)
	rec("register e2e", register(a))
	a.send(t, map[string]any{"t": "registered", "proto": 2})
	waitState("connected")
	a.send(t, map[string]any{"t": "hreq", "id": "p1", "method": "GET", "path": "/api/mobile-relay/status"})
	rec("hreq plaintext on e2e", a.exchange(t, "p1"))
	a.send(t, map[string]any{"t": "wopen", "id": "pw", "path": "/ws/settings"})
	rec("wopen plaintext on e2e", string(a.next(t).data))

	// A phone through the E2E tunnel (the Go initiator plays the phone).
	p := ctOpenPhone(t, a, "tun", code)
	p.s.SendFrame(ctFrame("t", "hreq", "id", "1", "method", "POST", "path", "/api/mobile-relay/e2e",
		"headers", ctFrame("content-type", "application/json"), "b", []byte(`{"enabled":"x"}`)))
	rec("e2e hreq", p.exchange(t, "1"))
	p.s.SendFrame(ctFrame("t", "hreq", "id", "2", "method", "POST", "path", "/api/mobile-relay/e2e",
		"headers", ctFrame("content-type", "application/json"), "stream", true))
	p.s.SendFrame(ctFrame("t", "hbody", "id", "2", "b", []byte(`{"enabled":7}`)))
	p.s.SendFrame(ctFrame("t", "hreqend", "id", "2"))
	rec("e2e hreq streamed", p.exchange(t, "2"))
	p.s.SendFrame(ctFrame("t", "hreq", "id", "3", "method", "GET", "path", "/__alma_lan__", "headers", jsonx.NewObject()))
	rec("e2e lan", p.exchange(t, "3"))
	p.s.SendFrame(ctFrame("t", "hreq", "id", "4", "method", "POST", "path", "/api/handoff/tool-approvals",
		"headers", ctFrame("content-type", "application/json"), "b", []byte(`{}`)))
	rec("e2e handoff", p.exchange(t, "4"))
	p.s.SendFrame(ctFrame("t", "wopen", "id", "ws1", "path", "/ws/settings"))
	rec("e2e wopen", string(jsonx.Marshal(p.next(t))))
	p.s.SendFrame(ctFrame("t", "wclose", "id", "ws1", "code", 1000.0))
	p.s.SendFrame(ctFrame("t", "wopen", "id", "ws2", "path", "/ws/handoff/tool-approvals"))
	rec("e2e handoff wopen", string(jsonx.Marshal(p.next(t))))
	p.s.SendFrame(ctFrame("t", "wclose", "id", "ws2", "code", 1000.0))

	// Disabling closes the socket.
	d := c.post("/api/mobile-relay/disable", nil).Want(200).Obj()
	rec("disable", fmt.Sprint(d["state"]))
	rec("disable closed", a.waitClosed(t))

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "mobile-relay-link.golden.txt")
	want, _ := os.ReadFile(golden)
	if got == string(want) {
		return
	}
	wl := strings.Split(string(want), "\n")
	gl := strings.Split(got, "\n")
	for i := 0; i < len(gl) || i < len(wl); i++ {
		var g, w string
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if g != w {
			t.Errorf("line %d:\n got %.2000s\nwant %.2000s", i+1, g, w)
			break
		}
	}
	t.Fatalf("differs from %s; got:\n%s", golden, got)
}

// ctPhone is the initiator end of an E2E tunnel through the mock relay.
// It is pumped from the test goroutine: next feeds the tunnel's binary
// frames to the session until an inner frame comes out.
type ctPhone struct {
	a      *ctRelayAgent
	id     string
	s      *relaye2e.Session
	frames []*jsonx.Object
	ready  bool
	errs   []string
}

func ctFrame(kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

func ctOpenPhone(t *testing.T, a *ctRelayAgent, id, code string) *ctPhone {
	t.Helper()
	a.send(t, map[string]any{"t": "wopen", "id": id, "path": "/__alma_e2e__"})
	if f := a.next(t); string(f.data) != `{"t":"wopened","id":"`+id+`"}` {
		t.Fatalf("e2e wopen: %s", f.data)
	}
	p := &ctPhone{a: a, id: id}
	p.s = relaye2e.NewSession(relaye2e.Options{
		Role: relaye2e.Initiator, Code: code, StreamedBodies: true, ResponseWindow: true,
		Send: func(data []byte, text bool) {
			kind := byte(3)
			if text {
				kind = 4
			}
			a.sendBinary(t, kind, id, data)
		},
		OnReady: func() { p.ready = true },
		OnFrame: func(f *jsonx.Object) { p.frames = append(p.frames, f) },
		OnError: func(msg string) { p.errs = append(p.errs, msg) },
	})
	if err := p.s.Start(); err != nil {
		t.Fatal(err)
	}
	for !p.ready {
		p.pump(t)
	}
	return p
}

func (p *ctPhone) pump(t *testing.T) {
	t.Helper()
	f := p.a.next(t)
	if f.text || len(f.data) < 2 || string(f.data[2:2+int(f.data[1])]) != p.id {
		t.Fatalf("frame outside the tunnel: %q", f.data)
	}
	p.s.OnMessage(f.data[2+int(f.data[1]):], f.data[0] == 4)
	if len(p.errs) > 0 {
		t.Fatalf("phone: %v", p.errs)
	}
}

func (p *ctPhone) next(t *testing.T) *jsonx.Object {
	t.Helper()
	for len(p.frames) == 0 {
		p.pump(t)
	}
	f := p.frames[0]
	p.frames = p.frames[1:]
	return f
}

// exchange renders one inner HTTP response (hack, hres, hchunk, hend).
func (p *ctPhone) exchange(t *testing.T, id string) string {
	t.Helper()
	var out []string
	var body []byte
	for {
		f := p.next(t)
		if jsonx.ToString(f.Val("id")) != id && f.Val("t") != "hrack" {
			t.Fatalf("inner frame %s", jsonx.Marshal(f))
		}
		switch f.Val("t") {
		case "hack":
			out = append(out, fmt.Sprintf("hack n=%v", f.Val("n")))
		case "hres":
			hs, _ := jsonx.AsObject(f.Val("headers"))
			var kv []string
			if hs != nil {
				keys := append([]string(nil), hs.Keys()...)
				sort.Strings(keys)
				for _, k := range keys {
					if !ctRelayHeaderSkip[k] {
						kv = append(kv, k+"="+fmt.Sprint(hs.Val(k)))
					}
				}
			}
			out = append(out, fmt.Sprintf("hres %v [%s]", f.Val("status"), strings.Join(kv, " ")))
		case "hchunk":
			b, _ := f.Val("b").([]byte)
			body = append(body, b...)
		case "hend":
			if id == "3" {
				// LAN candidates are this machine's addresses: keep the keys.
				// tailnet (6266344f3) is there only on a host with a
				// Tailscale address: it must list exactly those, and is left
				// out of the record so the golden holds on every host.
				var m map[string]any
				if json.Unmarshal(body, &m) == nil {
					want := ctTailnetHosts()
					if got, has := m["tailnet"]; has || len(want) > 0 {
						var have []string
						arr, _ := got.([]any)
						for _, a := range arr {
							have = append(have, fmt.Sprint(a))
						}
						sort.Strings(have)
						if !has || strings.Join(have, ",") != strings.Join(want, ",") {
							return fmt.Sprintf("tailnet %v (has %v), this host's %v", have, has, want)
						}
						delete(m, "tailnet")
					}
					var keys []string
					for k := range m {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					body = []byte("keys " + strings.Join(keys, ","))
				}
			}
			p.s.SendFrame(ctFrame("t", "hrack", "n", float64(len(body))))
			return strings.Join(append(out, "body "+string(body), "hend"), " | ")
		default:
			return strings.Join(append(out, string(jsonx.Marshal(f))), " | ")
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// ctTailnetHosts is lan-direct-server.ts tailnetHosts() for this machine,
// sorted: its non-internal IPv4 addresses in 100.64.0.0/10.
func ctTailnetHosts() []string {
	cgnat := netip.MustParsePrefix("100.64.0.0/10")
	var out []string
	ifs, _ := net.Interfaces()
	for _, it := range ifs {
		if it.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := it.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(n.IP)
			if !ok || !ip.Unmap().Is4() || !cgnat.Contains(ip.Unmap()) {
				continue
			}
			if s := ip.Unmap().String(); !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out
}
