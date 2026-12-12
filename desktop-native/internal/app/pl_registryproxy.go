package app

// The plugin marketplace's registry fetch goes through Settings → Network's
// proxy, as the Electron window's fetch did (its session took that proxy),
// and with no proxy set there through the system's (netproxy: the proxy
// environment, then the OS settings with PAC files). A VPN client that sets
// itself as the system proxy is how most people reach GitHub where it is
// blocked; with Go's default client the marketplace stayed empty for them
// (yetone/alma-releases#964).

import (
	"net/http"
	"net/url"

	"github.com/egoist/mygo/netproxy"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// plSystemProxy is replaced by tests.
var plSystemProxy = netproxy.Proxy

// plRegistryProxy is the registry fetch's proxy for a request.
func plRegistryProxy(get func() herdr.RemoteProxySettings) func(*http.Request) (*url.URL, error) {
	setting := herdr.RemoteProxyFunc(get)
	return func(r *http.Request) (*url.URL, error) {
		if !get().Enabled {
			return plSystemProxy(r)
		}
		return setting(r)
	}
}

var plRegistryHTTP = func() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = plRegistryProxy(fxNetProxyGet)
	return &http.Client{Transport: tr}
}()
