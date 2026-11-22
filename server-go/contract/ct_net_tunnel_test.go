//go:build contract

package contract

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/relaye2e"
)

// TestCtNetTunnelThroughRelay: a desktop connected from elsewhere browses
// through this computer (Discord: _hyvex_a). Its proxy opens
// /ws/net-tunnel?to=host:port over the pairing's E2E tunnel; the page's
// bytes go out from here and the answer comes back, through the relay and
// the responder as they run for a real pairing (the Go initiator plays the
// connected desktop).
func TestCtNetTunnelThroughRelay(t *testing.T) {
	if ctServer() == "node" {
		t.Skip("Go only: /ws/net-tunnel is the Go server's (internal/nettunnel); Node has none")
	}
	c := newClient(t)
	st := c.get("/api/mobile-relay/status").Want(200).Obj()
	if st["hasToken"] == true || st["enabled"] == true {
		t.Skipf("this server already has Remote Access set up")
	}
	t.Cleanup(func() {
		c.post("/api/mobile-relay/disable", nil)
		c.put("/api/settings", map[string]any{"mobileRelay": map[string]any{"enabled": false, "serverUrl": "", "connectCode": ""}})
	})
	big := strings.Repeat("0123456789abcdef", 64<<10) // 1 MiB: many tunnel messages
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/big" {
			w.Header().Set("Content-Length", fmt.Sprint(len(big)))
			io.WriteString(w, big)
			return
		}
		fmt.Fprintf(w, "lan page %s %s", r.Method, r.URL.Path)
	}))
	defer page.Close()
	target := strings.TrimPrefix(page.URL, "http://")

	relay := newCtMockRelay(t)
	e := c.post("/api/mobile-relay/enable", map[string]any{"serverUrl": relay.srv.URL, "e2eEncryption": false}).Want(200).Obj()
	code := strings.TrimPrefix(str(e["connectUrl"]), relay.srv.URL+"/c/")
	if code == "" || code == str(e["connectUrl"]) {
		t.Fatalf("enable: %v", e)
	}
	a := relay.accept(t, ctSha256Hex(code))
	a.next(t) // register
	a.send(t, map[string]any{"t": "registered", "proto": 2})
	c.post("/api/mobile-relay/e2e", map[string]any{"enabled": true}).Want(200)
	a.waitClosed(t)
	a = relay.accept(t, ctSha256Hex(relaye2e.DeriveRoutingToken(code)))
	if f := a.next(t); !strings.Contains(string(f.data), `"t":"register"`) {
		t.Fatalf("first frame %s", f.data)
	}
	a.send(t, map[string]any{"t": "registered", "proto": 2})
	eventually(t, 15*time.Second, "relay connected", func() bool {
		return c.get("/api/mobile-relay/status").Want(200).Obj()["state"] == "connected"
	})
	p := ctOpenPhone(t, a, "tun", code)

	// open dials target from the host; it answers "open" once connected.
	open := func(id, to string) {
		t.Helper()
		p.s.SendFrame(ctFrame("t", "wopen", "id", id, "path", "/ws/net-tunnel?to="+url.QueryEscape(to)))
		if f := p.next(t); f.Val("t") != "wopened" {
			t.Fatalf("wopen: %s", jsonx.Marshal(f))
		}
		if f := p.next(t); f.Val("t") != "wmsg" || f.Val("s") != "open" {
			t.Fatalf("want open, got %s", jsonx.Marshal(f))
		}
	}
	// response reads the socket's bytes until one whole HTTP response came.
	var pending []byte
	response := func(id string) (*http.Response, string) {
		t.Helper()
		for {
			if i := bytes.Index(pending, []byte("\r\n\r\n")); i >= 0 {
				var n int
				head := string(pending[:i])
				for _, l := range strings.Split(head, "\r\n") {
					if k, v, ok := strings.Cut(l, ":"); ok && strings.EqualFold(k, "Content-Length") {
						fmt.Sscan(strings.TrimSpace(v), &n)
					}
				}
				if len(pending) >= i+4+n {
					raw := pending[:i+4+n]
					pending = pending[i+4+n:]
					resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
					if err != nil {
						t.Fatalf("response: %v\n%q", err, raw)
					}
					body, _ := io.ReadAll(resp.Body)
					return resp, string(body)
				}
			}
			f := p.next(t)
			if jsonx.ToString(f.Val("id")) != id {
				continue
			}
			switch f.Val("t") {
			case "wmsg":
				b, _ := f.Val("b").([]byte)
				pending = append(pending, b...)
			default:
				t.Fatalf("socket ended before the response (%d bytes): %s", len(pending), jsonx.Marshal(f))
			}
		}
	}
	send := func(id, s string) { p.s.SendFrame(ctFrame("t", "wmsg", "id", id, "b", []byte(s))) }

	open("n1", target)
	// Two requests on one connection (keep-alive), a large answer between.
	send("n1", "GET /lan HTTP/1.1\r\nHost: "+target+"\r\n\r\n")
	if _, body := response("n1"); body != "lan page GET /lan" {
		t.Fatalf("first answer %q", body)
	}
	send("n1", "GET /big HTTP/1.1\r\nHost: "+target+"\r\n\r\n")
	if _, body := response("n1"); body != big {
		t.Fatalf("big answer: %d bytes, want %d", len(body), len(big))
	}
	send("n1", "POST /form HTTP/1.1\r\nHost: "+target+"\r\nContent-Length: 3\r\n\r\nabc")
	if _, body := response("n1"); body != "lan page POST /form" {
		t.Fatalf("third answer %q", body)
	}
	p.s.SendFrame(ctFrame("t", "wclose", "id", "n1", "code", 1000.0))

	// Nobody listening there: the socket closes with why, before "open".
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := ln.Addr().String()
	ln.Close()
	p.s.SendFrame(ctFrame("t", "wopen", "id", "n2", "path", "/ws/net-tunnel?to="+url.QueryEscape(dead)))
	for {
		f := p.next(t)
		if jsonx.ToString(f.Val("id")) != "n2" || f.Val("t") == "wopened" {
			continue
		}
		if f.Val("t") != "wclose" || jsonx.ToNumber(f.Val("code")) != 4502 || jsonx.ToString(f.Val("reason")) == "" {
			t.Fatalf("unreachable: %s", jsonx.Marshal(f))
		}
		break
	}
}
