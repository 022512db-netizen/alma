package mygo

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo/internal/platform"
)

// ProxyMode is how the pages of a session reach the network
// (Proxy.Mode).
type ProxyMode int

const (
	// ProxySystem uses the system's proxy settings, which pages use by
	// default.
	ProxySystem = ProxyMode(platform.ProxySystem)
	// ProxyDirect connects directly, whatever the system's settings. macOS
	// cannot: its pages keep the system's settings.
	ProxyDirect = ProxyMode(platform.ProxyDirect)
	// ProxyFixed goes through the proxy Proxy names.
	ProxyFixed = ProxyMode(platform.ProxyFixed)
)

// Proxy is the proxy of a session's pages (Session.SetProxy), as
// Electron's session.setProxy takes it.
type Proxy struct {
	Mode ProxyMode
	// Scheme is the proxy's protocol for ProxyFixed: "http", which
	// tunnels HTTPS with CONNECT, or "socks5".
	Scheme string
	Host   string
	Port   int
	// Username and Password sign in to the proxy when it asks: on macOS
	// the session answers it; on Linux and Windows the pages' auth handler
	// (Page.SetAuthHandler) does, asked with the proxy's host and port.
	Username, Password string
}

// SetProxy routes the requests the session's pages make from now on
// through p: their pages, and what the pages load. Loopback hosts are
// reached directly. The session keeps p for the pages it opens later.
//
//   - macOS 14 or newer: the data store's proxyConfigurations.
//   - Older macOS: a session's store takes the proxy SetProxy named
//     before its first page, when it is made (in memory, as stores are
//     there); a different proxy later returns an error that is
//     errors.ErrUnsupported (errors.Is), as does the default session.
//   - Linux: the web context's network proxy settings (WebKitGTK 2.32).
//   - Windows: WebView2 takes its proxy as its browser's arguments, from
//     its start. A named session's pages run in a browser of the proxy
//     it named before its first page (with a user data folder of its own,
//     WebView2Proxy); a different proxy later returns
//     ErrProxyNeedsRestart. The default session's proxy is that of every
//     page of the app's browser: named before the first page shows, or
//     at the next run of the app (ErrProxyNeedsRestart).
//
// SessionProxyLive tells whether changes apply at once.
//
// It is safe from any goroutine once the app is running.
func (s *Session) SetProxy(p Proxy) error {
	needsApp("Session.SetProxy")
	cfg := platform.ProxyConfig{Mode: platform.ProxyMode(p.Mode), Scheme: p.Scheme, Host: p.Host, Port: p.Port, Username: p.Username, Password: p.Password}
	if cfg.Mode == platform.ProxyFixed && (cfg.Host == "" || cfg.Port <= 0 || cfg.Port > 65535) {
		return fmt.Errorf("mygo: Session.SetProxy: no proxy host and port")
	}
	var err error
	onMain(func() {
		s.proxy = &cfg
		if s.store == nil && runtime.GOOS == "linux" && !s.isDefault() {
			// The store takes s.proxy when a page first needs it
			// (dataStore). Making it here would start a WebKit network
			// process for a session no page uses yet, and a spawn that
			// fails then aborts the app (alma-releases#548).
			return
		}
		store, e := s.dataStore()
		if e != nil {
			err = e
			return
		}
		err = applySessionProxy(store, cfg)
	})
	return err
}

// ErrProxyNeedsRestart is returned by Session.SetProxy on Windows for a
// proxy named once WebView2's browser runs: it applies at the next run.
var ErrProxyNeedsRestart = platform.ErrProxyNeedsRestart

// applySessionProxy sets the proxy of store. Main thread only.
func applySessionProxy(store platform.DataStore, cfg platform.ProxyConfig) error {
	pc, ok := backend().App().(platform.ProxyController)
	if !ok {
		return platform.ErrUnsupported
	}
	return pc.SetDataStoreProxy(store, cfg)
}

// SessionProxyLive reports whether Session.SetProxy applies at once to the
// pages of a session that already runs, in every mode: false before macOS
// 14 (a session's proxy is the one it named before its first page) and on
// Windows (the one it named before its first page; see SetProxy). It is
// true on macOS 14 or newer for the system's settings and a fixed proxy,
// though ProxyDirect there stays the system's.
func SessionProxyLive() bool {
	needsApp("SessionProxyLive")
	live := true
	onMain(func() {
		if r, ok := backend().App().(platform.ProxyLiveReporter); ok {
			live = r.ProxyLive()
		}
	})
	return live
}
