package herdr

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRemoteProxyURL(t *testing.T) {
	for _, c := range []struct {
		s    RemoteProxySettings
		want string
	}{
		{RemoteProxySettings{Enabled: false, Type: "http", Host: "h", Port: 1}, ""},
		{RemoteProxySettings{Enabled: true, Type: "http", Host: "", Port: 1}, ""},
		{RemoteProxySettings{Enabled: true, Type: "http", Host: "proxy.lan", Port: 8080}, "http://proxy.lan:8080"},
		{RemoteProxySettings{Enabled: true, Type: "https", Host: "p", Port: 443, Username: "a b", Password: "p@ss"}, "https://a%20b:p%40ss@p:443"},
		{RemoteProxySettings{Enabled: true, Type: "socks5", Host: "::1", Port: 1080}, "socks5://[::1]:1080"},
	} {
		got := ""
		if u := RemoteProxyURL(c.s); u != nil {
			got = u.String()
		}
		if got != c.want {
			t.Errorf("%+v: %q, want %q", c.s, got, c.want)
		}
	}
	req, _ := http.NewRequest("GET", "https://relay.alma.now/x", nil)
	if u, err := RemoteProxyFunc(func() RemoteProxySettings { return RemoteProxySettings{} })(req); u != nil || err != nil {
		t.Errorf("off: %v %v, want direct", u, err)
	}
	if u, _ := RemoteProxyFunc(nil)(req); u != nil {
		t.Errorf("nil getter: %v", u)
	}
}

// rmtFwdProxy is a plain HTTP forward proxy that also carries upgrades.
func rmtFwdProxy(t *testing.T, hits *atomic.Int32) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		up, err := net.Dial("tcp", r.URL.Host)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		hj, _ := w.(http.Hijacker)
		down, brw, err := hj.Hijack()
		if err != nil {
			up.Close()
			return
		}
		r.RequestURI = ""
		r.Header.Del("Proxy-Connection")
		if err := r.Write(up); err != nil {
			up.Close()
			down.Close()
			return
		}
		go func() { _, _ = io.Copy(up, brw.Reader); up.Close() }()
		_, _ = io.Copy(down, bufio.NewReader(up))
		down.Close()
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestRemoteHostsRelayProxy: with the app's proxy set, the relay socket
// goes through it, as getProxyNodeAgent sends it.
func TestRemoteHostsRelayProxy(t *testing.T) {
	rmtShorten(t)
	code := strings.Repeat("x", 43)
	relay := newRmtFake(t, code)
	var hits atomic.Int32
	px := rmtFwdProxy(t, &hits)
	pu, _ := url.Parse(px.URL)
	host, port, _ := net.SplitHostPort(pu.Host)
	var p int
	for _, ch := range port {
		p = p*10 + int(ch-'0')
	}
	m := rmtHostsFor(t, relay, "bbbbbbbbbbbbbbbb", false, nil)
	m.cfg.Proxy = RemoteProxyFunc(func() RemoteProxySettings {
		return RemoteProxySettings{Enabled: true, Type: "http", Host: host, Port: p}
	})
	info, err := m.Check(context.Background(), "test:"+relay.srv.URL+"|"+code)
	if err != nil || info.Host != "studio" {
		t.Fatalf("check through the proxy: %v %v", info, err)
	}
	if hits.Load() == 0 {
		t.Fatal("the relay socket did not go through the proxy")
	}
}
