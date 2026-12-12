package app

// Settings → Web Search → Advanced → Proxy (Discord: xinmm): the server's
// "scrape" request names the proxy Google's result page is read through
// (server-go webScrapeProxy), in place of Settings → Network's. The page
// then loads in a session of that proxy's own, set before its first page,
// which every engine takes (WebView2 and older macOS only at a session's
// start), so the in-app browser's sessions keep Settings → Network's proxy
// and a changed proxy is a new session, live without a restart.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

// brScrapeProxyOf reads the request's proxy: an HTTP or SOCKS5 one with a
// host and port; ok=false for none (an HTTPS proxy, which the web engines
// don't speak, is none too).
func brScrapeProxyOf(v any) (p mygo.Proxy, ok bool) {
	m, _ := v.(map[string]any)
	if m == nil {
		return p, false
	}
	scheme := brIabStr(m, "scheme")
	if scheme != "http" && scheme != "socks5" {
		return p, false
	}
	port := int(brIabNum(m, "port", 0))
	host := strings.TrimSpace(brIabStr(m, "host"))
	if host == "" || port <= 0 || port > 65535 {
		return p, false
	}
	return mygo.Proxy{Mode: mygo.ProxyFixed, Scheme: scheme, Host: host, Port: port,
		Username: brIabStr(m, "username"), Password: brIabStr(m, "password")}, true
}

// brScrapeSessionName names the session of one proxy (credentials included,
// so new ones are a new session rather than a stale sign-in).
func brScrapeSessionName(p mygo.Proxy) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%s\x00%s", p.Scheme, p.Host, p.Port, p.Username, p.Password)))
	return "alma-search-proxy-" + hex.EncodeToString(h[:6])
}

var brScrapeProxied struct {
	sync.Mutex
	set map[string]bool
}

// brScrapeProxySession is the session to read the page in through p, nil
// when p's could not take it (the page then goes through Settings →
// Network's). Off the UI thread: SetProxy waits on the main thread.
func brScrapeProxySession(p mygo.Proxy) *mygo.Session {
	name := brScrapeSessionName(p)
	sess := mygo.NewSession(name)
	brScrapeProxied.Lock()
	defer brScrapeProxied.Unlock()
	if brScrapeProxied.set[name] {
		return sess
	}
	if err := sess.SetProxy(p); err != nil {
		log.Printf("[web-search] search proxy %s:%d not applied: %v", p.Host, p.Port, err)
		return nil
	}
	if brScrapeProxied.set == nil {
		brScrapeProxied.set = map[string]bool{}
	}
	brScrapeProxied.set[name] = true
	return sess
}

// brScrapeProxyAuth answers p's sign-in with its credentials; anything
// else is cancelled, as x3ProxyAuth does.
func brScrapeProxyAuth(p mygo.Proxy) func(mygo.AuthRequest) mygo.AuthResponse {
	return func(req mygo.AuthRequest) mygo.AuthResponse {
		if p.Username == "" {
			return mygo.AuthResponse{}
		}
		if req.IsProxy || (strings.EqualFold(req.Host, p.Host) && req.Port == p.Port) {
			return mygo.AuthResponse{Username: p.Username, Password: p.Password}
		}
		return mygo.AuthResponse{}
	}
}
