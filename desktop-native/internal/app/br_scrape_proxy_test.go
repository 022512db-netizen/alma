package app

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestBrScrapeProxyOf(t *testing.T) {
	for _, v := range []any{nil, "http://x:1", map[string]any{}, map[string]any{"scheme": "https", "host": "h", "port": float64(443)},
		map[string]any{"scheme": "http", "host": " ", "port": float64(80)}, map[string]any{"scheme": "socks5", "host": "h", "port": float64(70000)}} {
		if _, ok := brScrapeProxyOf(v); ok {
			t.Fatalf("%v read as a proxy", v)
		}
	}
	p, ok := brScrapeProxyOf(map[string]any{"scheme": "socks5", "host": "127.0.0.1", "port": float64(1080), "username": "u", "password": "p"})
	want := mygo.Proxy{Mode: mygo.ProxyFixed, Scheme: "socks5", Host: "127.0.0.1", Port: 1080, Username: "u", Password: "p"}
	if !ok || p != want {
		t.Fatalf("got %+v %v", p, ok)
	}
}

func TestBrScrapeSessionName(t *testing.T) {
	a := mygo.Proxy{Mode: mygo.ProxyFixed, Scheme: "http", Host: "h", Port: 1}
	b := a
	b.Password = "x"
	if brScrapeSessionName(a) != brScrapeSessionName(a) || brScrapeSessionName(a) == brScrapeSessionName(b) {
		t.Fatal("one proxy must keep one session, and new credentials get a new one")
	}
}

func TestBrScrapeProxyAuth(t *testing.T) {
	p := mygo.Proxy{Mode: mygo.ProxyFixed, Scheme: "http", Host: "proxy.test", Port: 8080, Username: "u", Password: "p"}
	auth := brScrapeProxyAuth(p)
	if r := auth(mygo.AuthRequest{Host: "proxy.test", Port: 8080}); r.Username != "u" || r.Password != "p" {
		t.Fatalf("the proxy's challenge got %+v", r)
	}
	if r := auth(mygo.AuthRequest{Host: "www.google.com", Port: 443}); r.Username != "" {
		t.Fatal("a site's challenge got the proxy's credentials")
	}
	if r := brScrapeProxyAuth(mygo.Proxy{Host: "h", Port: 1})(mygo.AuthRequest{IsProxy: true}); r.Username != "" {
		t.Fatal("no credentials to give")
	}
}
