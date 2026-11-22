package nettunnel

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func echoServer(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 1024)
				for {
					n, err := c.Read(buf)
					if n > 0 {
						_, _ = c.Write(bytes.ToUpper(buf[:n]))
					}
					if err != nil {
						return
					}
				}
			}()
		}
	}()
	return l.Addr().String()
}

func server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { Serve(w, r, false) }))
	t.Cleanup(srv.Close)
	return srv
}

func TestTunnelCarriesBytesBothWays(t *testing.T) {
	addr := echoServer(t)
	srv := server(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+Path+"?to="+addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	typ, data, err := ws.Read(ctx)
	if err != nil || typ != websocket.MessageText || string(data) != "open" {
		t.Fatalf("open: %v %q %v", typ, data, err)
	}
	if err := ws.Write(ctx, websocket.MessageBinary, []byte("hello lan")); err != nil {
		t.Fatal(err)
	}
	var got []byte
	for len(got) < 9 {
		_, data, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, data...)
	}
	if string(got) != "HELLO LAN" {
		t.Fatalf("got %q", got)
	}
}

func TestBrowserPagesAreRefused(t *testing.T) {
	srv := server(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h := http.Header{}
	h.Set("Origin", "https://evil.example")
	_, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+Path+"?to=example.com:443", &websocket.DialOptions{HTTPHeader: h})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("want 403, got %v %v", resp, err)
	}
}

func TestUnreachableClosesWith4502(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	srv := server(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+Path+"?to="+addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = ws.Read(ctx)
	if websocket.CloseStatus(err) != 4502 {
		t.Fatalf("want 4502, got %v", err)
	}
}

func TestTarget(t *testing.T) {
	for to, ok := range map[string]bool{
		"192.168.1.10:80": true, "nas.lan:5000": true, "[::1]:8080": true,
		"host": false, "host:0": false, "host:70000": false, ":80": false, "a/b:80": false,
	} {
		r := httptest.NewRequest("GET", Path+"?to="+to, nil)
		if _, got := Target(r); got != ok {
			t.Errorf("%s: %v", to, got)
		}
	}
}
