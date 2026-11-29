package app

// The browser's local forwarding proxy. Origin applies Settings → Network's
// proxy to every browser partition at once, on every OS and in every mode
// (configureBrowserSession → applyProxyToSession, buildElectronProxyConfig
// in electron/network.ts:1082-1125): "direct" forces direct whatever the
// system names, and a change applies to the next request. The web engines
// here can't all do that natively: WebKit on macOS has no "direct" (an
// empty proxyConfigurations is the system's settings) and no per-store
// proxy before macOS 14, and WebView2 takes its proxy once, as its
// browser's arguments. So where the engine can't, the browser's sessions
// are pointed once at this forwarder on 127.0.0.1, which routes each
// connection by the settings of the moment: direct, the configured
// HTTP or SOCKS5 proxy (signed in with its credentials, as setupProxyAuth
// answers the challenge), or the system's proxy for the URL (netproxy:
// CFNetwork, WinHTTP, with PAC files). Loopback hosts never reach it: the
// engines go direct to them, as Chromium does.

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// z4Forwarder is the running forwarder.
type z4Forwarder struct {
	ln       net.Listener
	settings func() herdr.RemoteProxySettings
	tr       *http.Transport
	served   atomic.Int64 // requests and tunnels (tests)

	mu      sync.Mutex
	tunnels map[*z4Tunnel]struct{}
}

var z4Fwd = sync.OnceValue(func() *z4Forwarder {
	f, err := z4StartForwarder("127.0.0.1:0", x3BrowserProxyGet)
	if err != nil {
		log.Printf("[browser-env] proxy forwarder: %v", err)
		return nil
	}
	go f.z4FollowSystem() // z4_sysproxy.go
	return f
})

// z4StartForwarder listens on addr and routes by settings, read at each
// connection.
func z4StartForwarder(addr string, settings func() herdr.RemoteProxySettings) (*z4Forwarder, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	f := &z4Forwarder{ln: ln, settings: settings}
	f.tr = &http.Transport{
		// The transport speaks to HTTP proxies and SOCKS5 itself, with the
		// credentials of the URL.
		Proxy: func(req *http.Request) (*url.URL, error) { return f.upstream(req.URL) },
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
			return d.DialContext(ctx, network, z4TestAddr(addr))
		},
		MaxIdleConns:          64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableCompression:    true,
	}
	srv := &http.Server{Handler: f, ReadHeaderTimeout: 30 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	go srv.Serve(ln)
	return f, nil
}

// Port is the port the forwarder listens on.
func (f *z4Forwarder) Port() int { return f.ln.Addr().(*net.TCPAddr).Port }

// Close stops listening (tests).
func (f *z4Forwarder) Close() { f.ln.Close(); f.tr.CloseIdleConnections() }

// z4Upstream is buildElectronProxyConfig for one URL: nil is direct.
func z4Upstream(s herdr.RemoteProxySettings, target *url.URL) (*url.URL, error) {
	if !s.Enabled {
		return nil, nil
	}
	if s.Type == "system" {
		return netproxy.Proxy(&http.Request{URL: target, Header: http.Header{}})
	}
	if s.Host == "" || s.Port <= 0 {
		return nil, nil
	}
	// http and https proxies are both http://host:port for the pages.
	u := &url.URL{Scheme: "http", Host: net.JoinHostPort(s.Host, strconv.Itoa(s.Port))}
	if s.Type == "socks5" {
		u.Scheme = "socks5"
	}
	if s.Username != "" {
		u.User = url.UserPassword(s.Username, s.Password)
	}
	return u, nil
}

func (f *z4Forwarder) upstream(target *url.URL) (*url.URL, error) {
	// A tailnet (Tailscale) is reached by this machine's own route: a
	// proxy, which would look the MagicDNS name up in public DNS or send
	// 100.x out to the internet, never reaches it.
	if z4Loopback(target.Hostname()) || bpTailnet(target.Hostname()) {
		return nil, nil
	}
	return z4Upstream(f.settings(), target)
}

func z4Loopback(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (f *z4Forwarder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.served.Add(1)
	if r.Method == http.MethodConnect {
		f.tunnel(w, r)
		return
	}
	if r.URL == nil || !r.URL.IsAbs() {
		http.Error(w, "not a proxy request", http.StatusBadRequest)
		return
	}
	f.forward(w, r)
}

// tunnel answers CONNECT host:port.
func (f *z4Forwarder) tunnel(w http.ResponseWriter, r *http.Request) {
	addr := r.Host
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "443")
	}
	host, port, _ := net.SplitHostPort(addr)
	scheme := "https"
	if port == "80" {
		scheme = "http" // ws:// through the proxy
	}
	up, err := f.upstream(&url.URL{Scheme: scheme, Host: net.JoinHostPort(host, port)})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	conn, resp, err := z4DialVia(ctx, up, addr, r.Header.Get("Proxy-Authorization"))
	cancel()
	if resp != nil {
		// The upstream proxy's refusal (407 and its challenge) goes to the
		// page, whose auth handler answers it (x3ProxyAnswer).
		for k, vs := range resp.Header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		conn.Close()
		http.Error(w, "no hijack", http.StatusInternalServerError)
		return
	}
	client, buf, err := hj.Hijack()
	if err != nil {
		conn.Close()
		return
	}
	client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
	var in io.Reader = client
	if buf != nil && buf.Reader.Buffered() > 0 {
		in = io.MultiReader(io.LimitReader(buf.Reader, int64(buf.Reader.Buffered())), client)
	}
	t := f.track(scheme, addr, up, client, conn)
	defer f.untrack(t)
	z4Splice(client, &z4Active{in, t}, &z4ActiveConn{conn, t})
}

// z4Splice copies both ways until either side closes.
func z4Splice(client net.Conn, in io.Reader, up net.Conn) {
	done := make(chan struct{}, 2)
	go func() {
		io.Copy(up, in)
		if c, ok := up.(interface{ CloseWrite() error }); ok {
			c.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		io.Copy(client, up)
		if c, ok := client.(interface{ CloseWrite() error }); ok {
			c.CloseWrite()
		}
		done <- struct{}{}
	}()
	<-done
	<-done
	client.Close()
	up.Close()
}

// z4DialVia connects to addr through up (nil: directly). An HTTP proxy is
// asked with CONNECT, signed in with auth (the page's answer to an earlier
// challenge) or up's credentials; a refusal comes back as resp.
func z4DialVia(ctx context.Context, up *url.URL, addr, auth string) (net.Conn, *http.Response, error) {
	d := &net.Dialer{KeepAlive: 30 * time.Second}
	if up == nil {
		c, err := d.DialContext(ctx, "tcp", z4TestAddr(addr))
		return c, nil, err
	}
	proxyAddr := up.Host
	if up.Port() == "" {
		switch up.Scheme {
		case "https":
			proxyAddr = net.JoinHostPort(up.Hostname(), "443")
		case "socks5", "socks5h", "socks":
			proxyAddr = net.JoinHostPort(up.Hostname(), "1080")
		default:
			proxyAddr = net.JoinHostPort(up.Hostname(), "80")
		}
	}
	c, err := d.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		c.SetDeadline(dl)
		defer c.SetDeadline(time.Time{})
	}
	switch up.Scheme {
	case "socks5", "socks5h", "socks":
		if err := z4Socks5(c, up.User, addr); err != nil {
			c.Close()
			return nil, nil, err
		}
		return c, nil, nil
	case "https":
		tc := tls.Client(c, &tls.Config{ServerName: up.Hostname()})
		if err := tc.HandshakeContext(ctx); err != nil {
			c.Close()
			return nil, nil, err
		}
		c = tc
	}
	if auth == "" && up.User != nil {
		pw, _ := up.User.Password()
		auth = "Basic " + base64.StdEncoding.EncodeToString([]byte(up.User.Username()+":"+pw))
	}
	req := "CONNECT " + addr + " HTTP/1.1\r\nHost: " + addr + "\r\n"
	if auth != "" {
		req += "Proxy-Authorization: " + auth + "\r\n"
	}
	if _, err := io.WriteString(c, req+"\r\n"); err != nil {
		c.Close()
		return nil, nil, err
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		c.Close()
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		c.Close()
		resp.Body = io.NopCloser(strings.NewReader(string(body)))
		return nil, resp, nil
	}
	if br.Buffered() > 0 {
		return &z4BufConn{Conn: c, r: br}, nil, nil
	}
	return c, nil, nil
}

type z4BufConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *z4BufConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// z4Socks5 asks a SOCKS5 server (RFC 1928, RFC 1929 sign-in) for addr,
// the host name resolved by the proxy.
func z4Socks5(c net.Conn, user *url.Userinfo, addr string) error {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	port, _ := strconv.Atoi(portStr)
	methods := []byte{5, 1, 0}
	if user != nil {
		methods = []byte{5, 2, 0, 2}
	}
	if _, err := c.Write(methods); err != nil {
		return err
	}
	var rep [2]byte
	if _, err := io.ReadFull(c, rep[:]); err != nil {
		return err
	}
	if rep[0] != 5 {
		return errors.New("socks5: not a SOCKS5 server")
	}
	switch rep[1] {
	case 0:
	case 2:
		if user == nil {
			return errors.New("socks5: the proxy asks for a sign-in")
		}
		pw, _ := user.Password()
		u := user.Username()
		if len(u) > 255 || len(pw) > 255 {
			return errors.New("socks5: credentials too long")
		}
		b := append([]byte{1, byte(len(u))}, u...)
		b = append(append(b, byte(len(pw))), pw...)
		if _, err := c.Write(b); err != nil {
			return err
		}
		if _, err := io.ReadFull(c, rep[:]); err != nil {
			return err
		}
		if rep[1] != 0 {
			return errors.New("socks5: sign-in refused")
		}
	default:
		return errors.New("socks5: no acceptable sign-in method")
	}
	req := []byte{5, 1, 0}
	if ip := net.ParseIP(host); ip != nil && ip.To4() != nil {
		req = append(append(req, 1), ip.To4()...)
	} else if ip != nil {
		req = append(append(req, 4), ip.To16()...)
	} else {
		if len(host) > 255 {
			return errors.New("socks5: host name too long")
		}
		req = append(append(req, 3, byte(len(host))), host...)
	}
	req = append(req, byte(port>>8), byte(port))
	if _, err := c.Write(req); err != nil {
		return err
	}
	var head [4]byte
	if _, err := io.ReadFull(c, head[:]); err != nil {
		return err
	}
	if head[1] != 0 {
		return fmt.Errorf("socks5: connect refused (%d)", head[1])
	}
	skip := 0
	switch head[3] {
	case 1:
		skip = 4
	case 4:
		skip = 16
	case 3:
		var n [1]byte
		if _, err := io.ReadFull(c, n[:]); err != nil {
			return err
		}
		skip = int(n[0])
	}
	_, err = io.ReadFull(c, make([]byte, skip+2))
	return err
}

// z4Hop are the headers that stay between the page and the forwarder.
var z4Hop = []string{"Proxy-Connection", "Proxy-Authorization", "Keep-Alive", "Te", "Trailer"}

// forward sends an absolute-form http:// request on, through the
// transport, whose Proxy is the route of the moment.
func (f *z4Forwarder) forward(w http.ResponseWriter, r *http.Request) {
	out := r.Clone(r.Context())
	out.RequestURI = ""
	auth := r.Header.Get("Proxy-Authorization")
	for _, h := range z4Hop {
		out.Header.Del(h)
	}
	if auth != "" {
		if up, _ := f.upstream(r.URL); up != nil && up.Scheme == "http" && up.User == nil {
			out.Header.Set("Proxy-Authorization", auth)
		}
	}
	upgrade := strings.EqualFold(r.Header.Get("Connection"), "upgrade") || r.Header.Get("Upgrade") != ""
	if !upgrade {
		out.Header.Del("Connection")
		out.Header.Del("Upgrade")
	}
	resp, err := f.tr.RoundTrip(out)
	if err != nil {
		// Not a bare "EOF" for a page (Discord: _hyvex_a): what failed.
		http.Error(w, z4ForwardErr(r.URL, f.settings(), err), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	if resp.StatusCode == http.StatusSwitchingProtocols {
		rw, ok := resp.Body.(io.ReadWriteCloser)
		hj, ok2 := w.(http.Hijacker)
		if !ok || !ok2 {
			http.Error(w, "upgrade failed", http.StatusBadGateway)
			return
		}
		client, buf, err := hj.Hijack()
		if err != nil {
			return
		}
		resp.Header.Write(io.Discard)
		fmt.Fprintf(client, "HTTP/1.1 101 %s\r\n", http.StatusText(101))
		resp.Header.Write(client)
		io.WriteString(client, "\r\n")
		var in io.Reader = client
		if buf != nil && buf.Reader.Buffered() > 0 {
			in = io.MultiReader(io.LimitReader(buf.Reader, int64(buf.Reader.Buffered())), client)
		}
		z4Splice(client, in, z4RWConn{rw, client})
		return
	}
	w.WriteHeader(resp.StatusCode)
	if fl, ok := w.(http.Flusher); ok {
		buf := make([]byte, 32<<10)
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					return
				}
				fl.Flush()
			}
			if err != nil {
				return
			}
		}
	}
	io.Copy(w, resp.Body)
}

// z4RWConn is an upgraded response body as a net.Conn for z4Splice.
type z4RWConn struct {
	io.ReadWriteCloser
	peer net.Conn
}

func (c z4RWConn) LocalAddr() net.Addr                { return c.peer.LocalAddr() }
func (c z4RWConn) RemoteAddr() net.Addr               { return c.peer.RemoteAddr() }
func (c z4RWConn) SetDeadline(t time.Time) error      { return nil }
func (c z4RWConn) SetReadDeadline(t time.Time) error  { return nil }
func (c z4RWConn) SetWriteDeadline(t time.Time) error { return nil }

// z4ForwarderProxy is the session proxy that sends a browser session's
// pages to the forwarder.
func z4ForwarderProxy() (mygo.Proxy, bool) {
	f := z4Fwd()
	if f == nil {
		return mygo.Proxy{}, false
	}
	return mygo.Proxy{Mode: mygo.ProxyFixed, Scheme: "http", Host: "127.0.0.1", Port: f.Port()}, true
}

// z4PageProxy is the proxy a browser session is given for p, the one
// origin would apply (x3ProxyOf): where the engine can apply p itself and
// at once, p; otherwise the forwarder, which applies the settings of the
// moment.
//
//   - Linux (WebKitGTK): every mode, live: p.
//   - macOS: WebKit can't go direct, a store before macOS 14 takes its
//     proxy once, when made (mygo's DataStoreOptions.Proxy), and WebKit
//     keeps reusing a connection made through the proxy before a change
//     (Chromium keys its socket pools by proxy, so a change applies to the
//     next request): the forwarder, which closes those connections.
//   - Windows: a session's proxy is its WebView2 browser's arguments,
//     fixed when it starts (mygo runs the proxied sessions in a browser of
//     their own): the forwarder.
func z4PageProxy(p mygo.Proxy) mygo.Proxy {
	if runtime.GOOS == "linux" {
		return p
	}
	if fp, ok := z4ForwarderProxy(); ok {
		z4Fwd().reroute()
		return fp
	}
	return p
}

// z4IsForwarder reports whether a proxy challenge came from the forwarder
// (relaying the upstream proxy's), which x3ProxyAnswer then answers.
func z4IsForwarder(host string, port int) bool {
	if host != "127.0.0.1" && host != "localhost" {
		return false
	}
	if f := z4Fwd(); f != nil {
		return f.Port() == port
	}
	return false
}

// z4TestHosts maps names to addresses for direct connections (tests and
// cmd/z4probe: the engines reach private addresses directly whatever the
// proxy, so a probe's target needs a name). Empty in the app.
var z4TestHosts map[string]string

// z4TestAddr is addr with its host mapped by z4TestHosts.
func z4TestAddr(addr string) string {
	if len(z4TestHosts) == 0 {
		return addr
	}
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if to, ok := z4TestHosts[h]; ok {
		return net.JoinHostPort(to, p)
	}
	return addr
}

// z4Tunnel is a CONNECT tunnel the forwarder carries.
type z4Tunnel struct {
	target     *url.URL
	route      string // upstream proxy, "" for direct
	client, up net.Conn
	last       atomic.Int64 // unix nanos of the last byte either way
	stale      atomic.Bool
}

func z4Route(up *url.URL) string {
	if up == nil {
		return ""
	}
	return up.String()
}

func (f *z4Forwarder) track(scheme, addr string, up *url.URL, client, conn net.Conn) *z4Tunnel {
	t := &z4Tunnel{target: &url.URL{Scheme: scheme, Host: addr}, route: z4Route(up), client: client, up: conn}
	t.last.Store(time.Now().UnixNano())
	f.mu.Lock()
	if f.tunnels == nil {
		f.tunnels = map[*z4Tunnel]struct{}{}
	}
	f.tunnels[t] = struct{}{}
	f.mu.Unlock()
	return t
}

func (f *z4Forwarder) untrack(t *z4Tunnel) {
	f.mu.Lock()
	delete(f.tunnels, t)
	f.mu.Unlock()
}

// A tunnel of an earlier route closes when it rests z4StaleIdle, or when
// the page starts sending on it after a pause of z4StaleGap (a new request
// on a kept connection): the page then opens a new one, by the route of
// the moment, as Chromium's next request would take the new proxy (its
// socket pools are keyed by proxy). A busy one (a download, a socket)
// carries on until it rests.
const (
	z4StaleIdle = 300 * time.Millisecond
	z4StaleGap  = 30 * time.Millisecond
)

// reroute marks the tunnels whose route the settings changed and closes
// them as they rest.
func (f *z4Forwarder) reroute() {
	f.mu.Lock()
	var stale []*z4Tunnel
	for t := range f.tunnels {
		up, err := f.upstream(t.target)
		if err != nil || z4Route(up) != t.route {
			if !t.stale.Swap(true) {
				stale = append(stale, t)
			}
		}
	}
	f.mu.Unlock()
	if len(stale) == 0 {
		return
	}
	go func() {
		for len(stale) > 0 {
			rest := stale[:0]
			for _, t := range stale {
				if time.Since(time.Unix(0, t.last.Load())) >= z4StaleIdle {
					t.client.Close()
					t.up.Close()
				} else {
					rest = append(rest, t)
				}
			}
			stale = rest
			if len(stale) > 0 {
				time.Sleep(z4StaleIdle / 3)
			}
		}
	}()
}

// z4Active is a tunnel's reader noting activity.
type z4Active struct {
	r io.Reader
	t *z4Tunnel
}

func (a *z4Active) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if n > 0 {
		now := time.Now().UnixNano()
		if prev := a.t.last.Swap(now); a.t.stale.Load() && time.Duration(now-prev) >= z4StaleGap {
			a.t.client.Close()
			a.t.up.Close()
			return 0, net.ErrClosed
		}
	}
	return n, err
}

// z4ActiveConn is a tunnel's upstream noting activity.
type z4ActiveConn struct {
	net.Conn
	t *z4Tunnel
}

func (c *z4ActiveConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.t.last.Store(time.Now().UnixNano())
	}
	return n, err
}

func (c *z4ActiveConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

// z4ForwardErr is the text of a page the forwarder couldn't fetch: the
// site, the way it went (the proxy of Settings → Network, when one is
// set) and why.
func z4ForwardErr(u *url.URL, set herdr.RemoteProxySettings, err error) string {
	host := ""
	if u != nil {
		host = u.Host
	}
	msg := "Alma could not load " + host
	if set.Enabled && set.Type != "system" && set.Host != "" {
		msg += " through the proxy " + net.JoinHostPort(set.Host, strconv.Itoa(set.Port))
	}
	return msg + ": " + err.Error()
}
