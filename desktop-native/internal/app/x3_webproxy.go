package app

import (
	"errors"
	"log"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The in-app browser's web views (every environment, the agent's tabs and
// the IAB, which drive the same tabs) go through Settings → Network's
// proxy, as origin's configureBrowserSession applies applyProxyToSession
// to each browser partition when its first guest attaches and again on
// every network settings change (electron/browser-environments.ts:58-70,
// buildElectronProxyConfig in electron/network.ts:1082-1125), and as
// setupProxyAuth answers the proxy's sign-in (network.ts:1131-1144).

// x3ProxyOf is buildElectronProxyConfig: off is direct, "system" the OS's
// settings, http/https an HTTP proxy, socks5 a SOCKS one; no host or port
// is direct.
func x3ProxyOf(s herdr.RemoteProxySettings) mygo.Proxy {
	if !s.Enabled {
		return x3DirectProxy()
	}
	if s.Type == "system" {
		return mygo.Proxy{Mode: mygo.ProxySystem}
	}
	if s.Host == "" || s.Port <= 0 {
		return x3DirectProxy()
	}
	p := mygo.Proxy{Mode: mygo.ProxyFixed, Scheme: "http", Host: s.Host, Port: s.Port, Username: s.Username, Password: s.Password}
	if s.Type == "socks5" {
		p.Scheme = "socks5"
	}
	return p
}

// x3DirectProxy is origin's { mode: 'direct' }. WebView2 takes one proxy
// for every page of the app (artifact previews and widgets included, which
// origin leaves on the system's settings), so on Windows "off" keeps the
// system's settings rather than forcing every page direct.
func x3DirectProxy() mygo.Proxy {
	if runtime.GOOS == "windows" {
		return mygo.Proxy{Mode: mygo.ProxySystem}
	}
	return mygo.Proxy{Mode: mygo.ProxyDirect}
}

var x3ProxyLast struct {
	sync.Mutex
	p   mygo.Proxy
	set bool
}

// x3WebProxyChanged re-applies the proxy to every browser session after
// settings load (app.go loadSettings, after fxNetSetProxy).
func (a *App) x3WebProxyChanged() {
	if a.rcRemote() {
		return // rc_net.go: a remote chat's sessions browse through its computer
	}
	p := x3ProxyOf(x3BrowserProxyGet())
	x3ProxyLast.Lock()
	same := x3ProxyLast.set && x3ProxyLast.p == p
	x3ProxyLast.p, x3ProxyLast.set = p, true
	x3ProxyLast.Unlock()
	if same {
		return
	}
	a.update(func() {
		s := a.bpS()
		for k, sess := range s.sessions {
			if strings.HasPrefix(k, "@") {
				continue // a remote pane's: through its computer (bpSessionOn)
			}
			x3SetSessionProxy(sess, p)
		}
	})
}

// x3SessionProxy applies the current proxy to a browser session before
// bpEnsureView makes its web view, off the UI thread (SetProxy waits on
// the main thread, as NewWebView does), so the page's first request
// already goes through it.
func x3SessionProxy(sess *mygo.Session) {
	x3ProxyLast.Lock()
	p, set := x3ProxyLast.p, x3ProxyLast.set
	x3ProxyLast.Unlock()
	if !set {
		p = x3ProxyOf(x3BrowserProxyGet())
	}
	x3ApplyProxy(sess, p)
}

func x3SetSessionProxy(sess *mygo.Session, p mygo.Proxy) {
	if mygo.WebViewAvailable() {
		go x3ApplyProxy(sess, p)
	}
}

func x3ApplyProxy(sess *mygo.Session, p mygo.Proxy) {
	err := sess.SetProxy(z4PageProxy(p)) // z4_proxy.go: the forwarder where the engine can't

	if err != nil && !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, mygo.ErrProxyNeedsRestart) {
		log.Printf("[browser-env] proxy apply failed: %v", err)
	}
}

// x3ProxyAuth is setupProxyAuth for a browser tab's page: the proxy's
// challenge gets the configured credentials. WebView2 doesn't tell a
// proxy's challenge apart, so one from the proxy's host and port counts.
// Anything else is cancelled, as Electron does with no login handler.
func x3ProxyAuth(pg *mygo.Page) {
	pg.SetAuthHandler(func(req mygo.AuthRequest) mygo.AuthResponse {
		return x3ProxyAnswer(x3BrowserProxyGet(), req)
	})
}

func x3ProxyAnswer(s herdr.RemoteProxySettings, req mygo.AuthRequest) mygo.AuthResponse {
	if !s.Enabled || s.Username == "" || s.Type == "system" {
		return mygo.AuthResponse{}
	}
	fromProxy := req.IsProxy || (strings.EqualFold(req.Host, s.Host) && req.Port == s.Port) || z4IsForwarder(req.Host, req.Port)
	if !fromProxy {
		return mygo.AuthResponse{}
	}
	return mygo.AuthResponse{Username: s.Username, Password: s.Password}
}
