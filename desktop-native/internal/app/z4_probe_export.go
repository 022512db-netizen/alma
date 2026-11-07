//go:build z4probe

package app

import (
	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// Hooks for cmd/z4probe, which drives the proxy of a real web view.

// Z4ProbeSetProxy is Settings → Network changing to s for a browser
// session, as x3WebProxyChanged applies it.
func Z4ProbeSetProxy(sess *mygo.Session, s herdr.RemoteProxySettings) error {
	fxNetProxy.Store(&s)
	return sess.SetProxy(z4PageProxy(x3ProxyOf(s)))
}

// Z4ProbeForwarded is how many requests and tunnels the forwarder served.
func Z4ProbeForwarded() int64 {
	if f := z4Fwd(); f != nil {
		return f.served.Load()
	}
	return -1
}

// Z4ProbeHosts maps names to addresses for the forwarder's direct
// connections.
func Z4ProbeHosts(m map[string]string) { z4TestHosts = m }

// Z4ProbeAuth answers the proxy's challenges of pg as a browser tab's.
func Z4ProbeAuth(pg *mygo.Page) { x3ProxyAuth(pg) }

// Z4ProbeProvenance is the matched rules of the page's picked element i.
func Z4ProbeProvenance(pg *mygo.Page, i int, pageURL string) (any, error) {
	return z4Provenance(pg, i, pageURL)
}

// Z4OnInPageNav is z4OnInPageNav, the in-page navigations c4_browser.go
// sees.
func Z4OnInPageNav(pg *mygo.Page, fn func(url string), settle func()) (off func()) {
	return z4OnInPageNav(pg, fn, settle)
}
