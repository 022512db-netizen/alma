package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestParseProxy(t *testing.T) {
	for _, tc := range []struct {
		in                       string
		ok                       bool
		scheme, host, user, pass string
		port                     int
	}{
		{in: "", ok: false},
		{in: "  ", ok: false},
		{in: "127.0.0.1:7890", ok: true, scheme: "http", host: "127.0.0.1", port: 7890},
		{in: " http://127.0.0.1:7890/ ", ok: true, scheme: "http", host: "127.0.0.1", port: 7890},
		{in: "HTTPS://proxy.test", ok: true, scheme: "https", host: "proxy.test", port: 443},
		{in: "socks5h://u:p@10.0.0.2:1080", ok: true, scheme: "socks5", host: "10.0.0.2", port: 1080, user: "u", pass: "p"},
		{in: "socks://h:1080", ok: true, scheme: "socks5", host: "h", port: 1080},
		{in: "ftp://h:21", ok: false},
		{in: "http://:8080", ok: false},
	} {
		p, ok := ParseProxy(tc.in)
		if ok != tc.ok {
			t.Fatalf("%q: ok %v, want %v", tc.in, ok, tc.ok)
		}
		if !ok {
			continue
		}
		if p.Scheme() != tc.scheme || p.Host() != tc.host || p.Port() != tc.port || p.Username() != tc.user || p.Password() != tc.pass {
			t.Fatalf("%q: got %s %s %d %s %s", tc.in, p.Scheme(), p.Host(), p.Port(), p.Username(), p.Password())
		}
	}
}

// The web tools' proxy carries the request, with no network settings at
// all: a CONNECT tunnel to the target, as undici's ProxyAgent opens for
// every target.
func TestNetForwardViaProxy(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	px := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "not a tunnel", 400)
			return
		}
		conn, brw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		req, err := http.ReadRequest(brw.Reader)
		if err != nil {
			return
		}
		mu.Lock()
		asked = append(asked, r.Host+req.URL.RequestURI())
		mu.Unlock()
		io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 9\r\nConnection: close\r\n\r\nvia proxy")
	}))
	defer px.Close()
	res, err := NetForwardVia(context.Background(), nil, px.URL, "GET", "http://search.example/q?x=1", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Text(); got != "via proxy" {
		t.Fatalf("body %q", got)
	}
	tr := GlobalTransport{Proxy: px.URL}
	req, _ := http.NewRequest("GET", "http://search.example/r", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 2 || asked[0] != "search.example:80/q?x=1" || asked[1] != "search.example:80/r" {
		t.Fatalf("the proxy was asked for %q", asked)
	}
}
