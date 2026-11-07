//go:build darwin

package darwin

import (
	"fmt"
	"os"
	"strconv"

	"github.com/egoist/mygo/internal/platform"
)

// Proxies of sessions before macOS 14, which has no proxyConfigurations:
// WebKit's _WKWebsiteDataStoreConfiguration takes a CFNetwork proxy
// dictionary (macOS 10.15), so a store the session named a proxy for
// before its first page is made with it. Its proxy can't change after;
// an app that wants changes to apply at once names a local proxy of its
// own, which routes as it likes.

// legacyStores are the proxies of the stores made with one. Main thread.
var legacyStores = map[id]platform.ProxyConfig{}

// storeProxyLive reports whether stores take their proxy at any time
// (macOS 14). MYGO_TEST_LEGACY_STORE_PROXY=1 takes the older systems'
// way, for tests on a newer one.
func storeProxyLive() bool {
	if os.Getenv("MYGO_TEST_LEGACY_STORE_PROXY") == "1" {
		return false
	}
	return sendBool(class("WKWebsiteDataStore"), "instancesRespondToSelector:", uintptr(sel("setProxyConfigurations:")))
}

// ProxyLive is platform.ProxyLiveReporter.
func (a appController) ProxyLive() bool {
	var live bool
	withPool(func() { live = storeProxyLive() })
	return live
}

// legacyProxiedStore makes, before macOS 14, a non-persistent store whose
// proxy is opts.Proxy, retained; 0 where the store isn't made this way.
func legacyProxiedStore(opts platform.DataStoreOptions) id {
	if opts.Proxy == nil || opts.Proxy.Mode == platform.ProxySystem || storeProxyLive() {
		return 0
	}
	if !hasClass("_WKWebsiteDataStoreConfiguration") {
		return 0
	}
	ccls := class("_WKWebsiteDataStoreConfiguration")
	dcls := class("WKWebsiteDataStore")
	if !sendBool(ccls, "instancesRespondToSelector:", uintptr(sel("setProxyConfiguration:"))) ||
		!sendBool(ccls, "instancesRespondToSelector:", uintptr(sel("initNonPersistentConfiguration"))) ||
		!sendBool(dcls, "instancesRespondToSelector:", uintptr(sel("_initWithConfiguration:"))) {
		return 0
	}
	cfg := *opts.Proxy
	conf := send(send(ccls, "alloc"), "initNonPersistentConfiguration")
	if conf == 0 {
		return 0
	}
	send(conf, "setProxyConfiguration:", uintptr(proxyDictionary(cfg)))
	st := send(send(dcls, "alloc"), "_initWithConfiguration:", uintptr(conf))
	release(conf)
	if st != 0 {
		legacyStores[st] = cfg
	}
	return st
}

// proxyDictionary is cfg as CFNetwork's proxy settings (kCFNetworkProxies*
// keys): a fixed proxy for HTTP and HTTPS (CONNECT), or SOCKS; none of
// them enabled for ProxyDirect.
func proxyDictionary(cfg platform.ProxyConfig) id {
	d := send(class("NSMutableDictionary"), "dictionary")
	num := func(n int) id { return send(class("NSNumber"), "numberWithInt:", uintptr(n)) }
	set := func(k string, v id) { send(d, "setObject:forKey:", uintptr(v), uintptr(nsString(k))) }
	if cfg.Mode != platform.ProxyFixed {
		set("HTTPEnable", num(0))
		set("HTTPSEnable", num(0))
		set("SOCKSEnable", num(0))
		return d
	}
	if cfg.Scheme == "socks5" {
		set("SOCKSEnable", num(1))
		set("SOCKSProxy", nsString(cfg.Host))
		set("SOCKSPort", num(cfg.Port))
	} else {
		set("HTTPEnable", num(1))
		set("HTTPProxy", nsString(cfg.Host))
		set("HTTPPort", num(cfg.Port))
		set("HTTPSEnable", num(1))
		set("HTTPSProxy", nsString(cfg.Host))
		set("HTTPSPort", num(cfg.Port))
	}
	list := send(class("NSMutableArray"), "array")
	for _, h := range proxyLoopback {
		send(list, "addObject:", uintptr(nsString(h)))
	}
	set("ExceptionsList", list)
	return d
}

// legacyStoreProxy handles SetDataStoreProxy for a store made with a
// proxy, or any store when proxies can't change (before macOS 14): the
// same proxy is no change; another can't apply. It reports whether it
// handled the call.
func legacyStoreProxy(ds id, cfg platform.ProxyConfig, err *error) bool {
	made, ok := legacyStores[ds]
	if !ok {
		return false
	}
	if made != cfg {
		*err = fmt.Errorf("the proxy of a page's store is fixed when made before macOS 14 (it is %s): %w", describeProxy(made), platform.ErrUnsupported)
	}
	return true
}

func describeProxy(c platform.ProxyConfig) string {
	switch c.Mode {
	case platform.ProxyDirect:
		return "direct"
	case platform.ProxyFixed:
		return c.Scheme + "://" + c.Host + ":" + strconv.Itoa(c.Port)
	}
	return "the system's"
}
