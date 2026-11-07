//go:build windows && (amd64 || arm64)

package windows

import (
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/internal/platform"
)

// Proxies of sessions (mygo.Session.SetProxy): WebView2 has no proxy per
// profile, and takes its proxy as its browser's arguments at start, so the
// proxy named before the first page shows is every page's. A proxy that
// asks for credentials asks the page's auth handler
// (BasicAuthenticationRequested).

var proxyState struct {
	sync.Mutex
	args    string // the arguments of the proxy named last
	started bool   // the environment was created, with the arguments used
	used    string
}

// proxyArgumentsOf returns the browser's arguments of cfg.
func proxyArgumentsOf(cfg platform.ProxyConfig) string {
	switch cfg.Mode {
	case platform.ProxyDirect:
		return "--no-proxy-server"
	case platform.ProxyFixed:
		scheme := "http"
		if cfg.Scheme == "socks5" {
			scheme = "socks5"
		}
		host := cfg.Host
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		// Chromium reaches loopback hosts directly by itself.
		return "--proxy-server=" + scheme + "://" + host + ":" + strconv.Itoa(cfg.Port)
	}
	return ""
}

func proxyArguments() string {
	proxyState.Lock()
	defer proxyState.Unlock()
	return proxyState.args
}

// proxyStarted records the proxy the environment starts with.
func proxyStarted() {
	proxyState.Lock()
	proxyState.started, proxyState.used = true, proxyState.args
	proxyState.Unlock()
}

// SetDataStoreProxy names the proxy of every page; once the browser runs,
// a different one applies at the next run.
func (a appController) SetDataStoreProxy(store platform.DataStore, cfg platform.ProxyConfig) error {
	if s := storeOf(store); s != nil {
		return a.b.setStoreProxy(s, cfg) // proxy_env.go: an environment of its own
	}
	args := proxyArgumentsOf(cfg)
	proxyState.Lock()
	defer proxyState.Unlock()
	proxyState.args = args
	if proxyState.started && proxyState.used != args {
		return platform.ErrProxyNeedsRestart
	}
	return nil
}
