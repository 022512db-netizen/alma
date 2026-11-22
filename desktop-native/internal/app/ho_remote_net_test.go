package app

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// fakeHostSocket stands in for the host's /ws/net-tunnel: it dials ?to=
// from here and speaks the same messages.
type fakeHostSocket struct{ conn net.Conn }

func (s *fakeHostSocket) Send(text bool, data []byte) error {
	if s.conn == nil {
		return net.ErrClosed
	}
	_, err := s.conn.Write(data)
	return err
}
func (s *fakeHostSocket) Close(int, string) {
	if s.conn != nil {
		s.conn.Close()
	}
}

func fakeHostOpen(dials *atomic.Int32) hoNetOpen {
	return func(path string, h herdr.RemoteSocketHandlers) hoNetSocket {
		u, _ := url.Parse(path)
		s := &fakeHostSocket{}
		if u.Path != hoNetTunnelPath {
			go h.OnClose(1008, "bad path")
			return s
		}
		conn, err := net.Dial("tcp", u.Query().Get("to"))
		if err != nil {
			go h.OnClose(4502, err.Error())
			return s
		}
		dials.Add(1)
		s.conn = conn
		go func() {
			h.OnMessage(true, []byte("open"))
			buf := make([]byte, 4096)
			for {
				n, err := conn.Read(buf)
				if n > 0 {
					h.OnMessage(false, append([]byte(nil), buf[:n]...))
				}
				if err != nil {
					h.OnClose(1000, "")
					return
				}
			}
		}()
		return s
	}
}

func hoNetTestProxy(t *testing.T, dials *atomic.Int32) *hoNetProxy {
	open := fakeHostOpen(dials)
	px, err := hoStartNetProxy(func(ctx context.Context, addr string) (net.Conn, error) {
		return hoNetDial(ctx, open, addr)
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(px.Close)
	return px
}

func hoNetClient(px *hoNetProxy) *http.Client {
	pu, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(px.Port()))
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		Proxy:           http.ProxyURL(pu),
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}}
}

// Discord: _hyvex_a — the remote window's pages go out from the host:
// plain http as a proxied request, https through CONNECT.
func TestHoNetProxyGoesOutThroughTheHost(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "lan page "+r.URL.Path)
	}))
	defer site.Close()
	tlsSite := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "secure "+r.URL.Path)
	}))
	defer tlsSite.Close()

	var dials atomic.Int32
	c := hoNetClient(hoNetTestProxy(t, &dials))
	for _, tc := range []struct{ url, want string }{
		{site.URL + "/nas", "lan page /nas"},
		{tlsSite.URL + "/router", "secure /router"},
	} {
		resp, err := c.Get(tc.url)
		if err != nil {
			t.Fatalf("%s: %v", tc.url, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != tc.want {
			t.Fatalf("%s: %q", tc.url, body)
		}
	}
	if dials.Load() < 2 {
		t.Fatalf("the host dialled %d times, want both sites through it", dials.Load())
	}
}

func TestHoNetProxyUnreachableIs502(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	var dials atomic.Int32
	c := hoNetClient(hoNetTestProxy(t, &dials))
	resp, err := c.Get("http://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

// A page that rebinds its name to the proxy's port sends a plain path.
func TestHoNetProxyRefusesNonProxyRequests(t *testing.T) {
	var dials atomic.Int32
	px := hoNetTestProxy(t, &dials)
	resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(px.Port()) + "/x")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || dials.Load() != 0 {
		t.Fatalf("status %d dials %d", resp.StatusCode, dials.Load())
	}
}

func TestHoNetTarget(t *testing.T) {
	link := func(page string) string {
		return "https://" + hoNetOpenHost + "/?u=" + url.QueryEscape(page)
	}
	for _, c := range []struct {
		url  string
		user bool
		want string
	}{
		{link("http://192.168.1.10:5000/"), true, "http://192.168.1.10:5000/"},
		{link("https://nas.lan/"), true, "https://nas.lan/"},
		{link("https://nas.lan/"), false, ""},             // a script's pop-up
		{link("http://localhost:3000/"), true, ""},        // never this computer's
		{link("file:///etc/passwd"), true, ""},            // web pages only
		{"https://example.com/?u=https://a.b/", true, ""}, // not the link
		{"http://" + hoNetOpenHost + "/?u=https://a.b/", true, ""},
	} {
		got, ok := hoNetTarget(mygo.WindowOpenRequest{URL: c.url, UserInitiated: c.user})
		if got != c.want || ok != (c.want != "") {
			t.Errorf("hoNetTarget(%q, %v) = %q %v, want %q", c.url, c.user, got, ok, c.want)
		}
	}
}
