package app

import (
	"bufio"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// z4TestHTTPProxy is an HTTP proxy that wants user:pw, counting what it
// carried.
func z4TestHTTPProxy(t *testing.T, user, pw string) (addr string, hits *atomic.Int32) {
	hits = &atomic.Int32{}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pw))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != want {
			w.Header().Set("Proxy-Authenticate", `Basic realm="z4"`)
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		hits.Add(1)
		if r.Method == http.MethodConnect {
			up, err := net.Dial("tcp", z4TestAddr(r.Host))
			if err != nil {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))
			go func() { io.Copy(up, c); up.Close() }()
			io.Copy(c, up)
			c.Close()
			return
		}
		r.RequestURI = ""
		r.URL.Host = z4TestAddr(r.URL.Host)
		r.Header.Del("Proxy-Authorization")
		resp, err := http.DefaultTransport.RoundTrip(r)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.Header().Set("X-Via", "z4-http-proxy")
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String(), hits
}

// z4TestSocks5 is a SOCKS5 server with user/password sign-in.
func z4TestSocks5(t *testing.T, user, pw string) (addr string, hits *atomic.Int32) {
	hits = &atomic.Int32{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				h := make([]byte, 2)
				io.ReadFull(r, h)
				io.ReadFull(r, make([]byte, h[1]))
				c.Write([]byte{5, 2})
				io.ReadFull(r, h[:2])
				u := make([]byte, h[1])
				io.ReadFull(r, u)
				n, _ := r.ReadByte()
				p := make([]byte, n)
				io.ReadFull(r, p)
				if string(u) != user || string(p) != pw {
					c.Write([]byte{1, 1})
					return
				}
				c.Write([]byte{1, 0})
				head := make([]byte, 4)
				io.ReadFull(r, head)
				var host string
				switch head[3] {
				case 1:
					b := make([]byte, 4)
					io.ReadFull(r, b)
					host = net.IP(b).String()
				case 3:
					l, _ := r.ReadByte()
					b := make([]byte, l)
					io.ReadFull(r, b)
					host = string(b)
				}
				pb := make([]byte, 2)
				io.ReadFull(r, pb)
				port := int(pb[0])<<8 | int(pb[1])
				up, err := net.Dial("tcp", z4TestAddr(net.JoinHostPort(host, strconv.Itoa(port))))
				if err != nil {
					c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				hits.Add(1)
				c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				go func() { io.Copy(up, r); up.Close() }()
				io.Copy(c, up)
			}(c)
		}
	}()
	return ln.Addr().String(), hits
}

// The forwarder routes each connection by the settings of the moment:
// direct, an HTTP proxy signed in with the credentials (plain requests
// and CONNECT tunnels), SOCKS5 with its sign-in, and direct again, without
// restarting anything — what origin's applyProxyToSession does to a
// browser partition.
func TestZ4ForwarderRoutesLive(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello "+r.URL.Path)
	}))
	defer target.Close()
	// The forwarder never sends loopback hosts anywhere but direct, as the
	// engines don't send them to it: reach the target by a name that
	// isn't loopback but that the forwarder and the proxies map to it.
	tport := target.Listener.Addr().(*net.TCPAddr).Port
	host := "z4target.test"
	z4TestHosts = map[string]string{host: "127.0.0.1"}
	defer func() { z4TestHosts = nil }()
	targetURL := "http://" + net.JoinHostPort(host, strconv.Itoa(tport))

	hp, hpHits := z4TestHTTPProxy(t, "u", "p")
	sp, spHits := z4TestSocks5(t, "su", "sp")
	var mu sync.Mutex
	var cur herdr.RemoteProxySettings
	set := func(s herdr.RemoteProxySettings) { mu.Lock(); cur = s; mu.Unlock() }
	f, err := z4StartForwarder("127.0.0.1:0", func() herdr.RemoteProxySettings { mu.Lock(); defer mu.Unlock(); return cur })
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fwd, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(f.Port()))
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(fwd), DisableKeepAlives: true}}
	get := func(path string) (string, http.Header) {
		t.Helper()
		resp, err := client.Get(targetURL + path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, b)
		}
		return string(b), resp.Header
	}
	// tunnel opens a CONNECT tunnel through the forwarder and speaks plain
	// HTTP in it (the bytes TLS would be).
	tunnel := func(path string) string {
		t.Helper()
		c, err := net.Dial("tcp", fwd.Host)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		addr := net.JoinHostPort(host, strconv.Itoa(tport))
		io.WriteString(c, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")
		br := bufio.NewReader(c)
		resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("CONNECT %s: %v %v", path, err, resp)
		}
		io.WriteString(c, "GET "+path+" HTTP/1.1\r\nHost: "+addr+"\r\nConnection: close\r\n\r\n")
		r2, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r2.Body)
		return string(b)
	}

	// Off: direct.
	if body, h := get("/a"); body != "hello /a" || h.Get("X-Via") != "" {
		t.Fatalf("direct: %q %v", body, h)
	}
	if body := tunnel("/t1"); body != "hello /t1" || hpHits.Load() != 0 || spHits.Load() != 0 {
		t.Fatalf("direct tunnel: %q", body)
	}
	// An HTTP proxy with credentials, at once.
	h, p, _ := net.SplitHostPort(hp)
	port, _ := strconv.Atoi(p)
	set(herdr.RemoteProxySettings{Enabled: true, Type: "http", Host: h, Port: port, Username: "u", Password: "p"})
	if body, hd := get("/b"); body != "hello /b" || hd.Get("X-Via") != "z4-http-proxy" {
		t.Fatalf("http proxy: %q %v", body, hd)
	}
	if body := tunnel("/t2"); body != "hello /t2" {
		t.Fatalf("http tunnel: %q", body)
	}
	if hpHits.Load() != 2 {
		t.Fatalf("http proxy carried %d", hpHits.Load())
	}
	// Wrong credentials: the proxy's 407 reaches the page.
	set(herdr.RemoteProxySettings{Enabled: true, Type: "http", Host: h, Port: port, Username: "u", Password: "bad"})
	c, _ := net.Dial("tcp", fwd.Host)
	io.WriteString(c, "CONNECT example.invalid:443 HTTP/1.1\r\nHost: example.invalid:443\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: http.MethodConnect})
	c.Close()
	if err != nil || resp.StatusCode != http.StatusProxyAuthRequired || !strings.Contains(resp.Header.Get("Proxy-Authenticate"), "Basic") {
		t.Fatalf("407 relayed: %v %v", err, resp)
	}
	// SOCKS5 with its sign-in.
	h, p, _ = net.SplitHostPort(sp)
	port, _ = strconv.Atoi(p)
	set(herdr.RemoteProxySettings{Enabled: true, Type: "socks5", Host: h, Port: port, Username: "su", Password: "sp"})
	if body, hd := get("/c"); body != "hello /c" || hd.Get("X-Via") != "" {
		t.Fatalf("socks5: %q", body)
	}
	if body := tunnel("/t3"); body != "hello /t3" {
		t.Fatalf("socks5 tunnel: %q", body)
	}
	if spHits.Load() != 2 {
		t.Fatalf("socks5 carried %d", spHits.Load())
	}
	// Enabled with no host: direct, as buildElectronProxyConfig.
	set(herdr.RemoteProxySettings{Enabled: true, Type: "http"})
	before := hpHits.Load() + spHits.Load()
	if body, _ := get("/d"); body != "hello /d" || hpHits.Load()+spHits.Load() != before {
		t.Fatalf("no host: %q", body)
	}
}

// The page's proxy per OS: what x3ProxyOf names where the engine applies
// it live, the forwarder elsewhere.
func TestZ4UpstreamMatchesOrigin(t *testing.T) {
	u, _ := url.Parse("https://example.com/")
	cases := []struct {
		s    herdr.RemoteProxySettings
		want string
	}{
		{herdr.RemoteProxySettings{}, ""},
		{herdr.RemoteProxySettings{Enabled: true, Type: "http"}, ""},
		{herdr.RemoteProxySettings{Enabled: true, Type: "https", Host: "p", Port: 8443}, "http://p:8443"},
		{herdr.RemoteProxySettings{Enabled: true, Type: "socks5", Host: "s", Port: 1080, Username: "a", Password: "b"}, "socks5://a:b@s:1080"},
	}
	for _, c := range cases {
		got, err := z4Upstream(c.s, u)
		if err != nil {
			t.Fatal(err)
		}
		s := ""
		if got != nil {
			s = got.String()
		}
		if s != c.want {
			t.Errorf("%+v: %q, want %q", c.s, s, c.want)
		}
	}
}

// A kept tunnel of an earlier route closes when the page sends its next
// request on it after a change, so that request goes the new way, as
// Chromium's next request takes the new proxy.
func TestZ4RerouteClosesKeptTunnels(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello "+r.URL.Path)
	}))
	defer target.Close()
	z4TestHosts = map[string]string{"z4target.test": "127.0.0.1"}
	defer func() { z4TestHosts = nil }()
	_, tport, _ := net.SplitHostPort(target.Listener.Addr().String())
	addr := net.JoinHostPort("z4target.test", tport)
	var mu sync.Mutex
	var cur herdr.RemoteProxySettings
	f, err := z4StartForwarder("127.0.0.1:0", func() herdr.RemoteProxySettings { mu.Lock(); defer mu.Unlock(); return cur })
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(f.Port()))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	io.WriteString(c, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")
	br := bufio.NewReader(c)
	if resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect}); err != nil || resp.StatusCode != 200 {
		t.Fatalf("CONNECT: %v %v", err, resp)
	}
	get := func(path string) (string, error) {
		io.WriteString(c, "GET "+path+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")
		r, err := http.ReadResponse(br, nil)
		if err != nil {
			return "", err
		}
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		return string(b), err
	}
	if body, err := get("/a"); body != "hello /a" {
		t.Fatalf("first: %q %v", body, err)
	}
	// The same route: the tunnel carries on.
	f.reroute()
	time.Sleep(2 * z4StaleGap)
	if body, err := get("/b"); body != "hello /b" {
		t.Fatalf("same route: %q %v", body, err)
	}
	hp, _ := z4TestHTTPProxy(t, "u", "p")
	h, p, _ := net.SplitHostPort(hp)
	port, _ := strconv.Atoi(p)
	mu.Lock()
	cur = herdr.RemoteProxySettings{Enabled: true, Type: "http", Host: h, Port: port, Username: "u", Password: "p"}
	mu.Unlock()
	f.reroute()
	time.Sleep(2 * z4StaleGap)
	if body, err := get("/c"); err == nil {
		t.Fatalf("a kept tunnel of the old route carried %q", body)
	}
}

// A tailnet is reached directly whatever the proxy: a proxy cannot look up
// a MagicDNS name or route to 100.64.0.0/10 (Discord: soulz).
func TestZ4TailnetGoesDirect(t *testing.T) {
	proxy := herdr.RemoteProxySettings{Enabled: true, Type: "http", Host: "p", Port: 7890}
	f := &z4Forwarder{settings: func() herdr.RemoteProxySettings { return proxy }}
	for raw, direct := range map[string]bool{
		"http://100.101.102.103:8080/": true,
		"http://[fd7a:115c:a1e0::1]/":  true,
		"https://nas.tail1234.ts.net/": true,
		"http://127.0.0.1:3000/":       true,
		"http://100.128.0.1/":          false, // outside 100.64.0.0/10
		"https://example.com/":         false,
		"https://ts.net.example.com/":  false,
	} {
		u, _ := url.Parse(raw)
		up, err := f.upstream(u)
		if err != nil {
			t.Fatal(err)
		}
		if (up == nil) != direct {
			t.Errorf("%s: upstream %v, want direct=%v", raw, up, direct)
		}
	}
}
