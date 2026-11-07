//go:build darwin

package darwin

import (
	"fmt"
	"strconv"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/internal/platform"
)

// Proxies of sessions (mygo.Session.SetProxy): WKWebsiteDataStore's
// proxyConfigurations (macOS 14), an array of Network.framework's
// nw_proxy_config_t. An empty array leaves the store to the system's
// settings; WebKit has no way to go direct while the system names a
// proxy.

type nwProxyFuncs struct {
	endpointCreateHost func(host, port string) uintptr
	httpConnect        func(endpoint, tls uintptr) uintptr
	socks5             func(endpoint uintptr) uintptr
	setCredentials     func(cfg uintptr, user, password string)
	addExcluded        func(cfg uintptr, domain string)
}

var nwProxyAPI = sync.OnceValue(func() *nwProxyFuncs {
	lib, err := purego.Dlopen("/System/Library/Frameworks/Network.framework/Network", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil
	}
	for _, name := range []string{"nw_endpoint_create_host", "nw_proxy_config_create_http_connect", "nw_proxy_config_create_socksv5", "nw_proxy_config_set_username_and_password", "nw_proxy_config_add_excluded_domain"} {
		if _, err := purego.Dlsym(lib, name); err != nil {
			return nil
		}
	}
	f := &nwProxyFuncs{}
	purego.RegisterLibFunc(&f.endpointCreateHost, lib, "nw_endpoint_create_host")
	purego.RegisterLibFunc(&f.httpConnect, lib, "nw_proxy_config_create_http_connect")
	purego.RegisterLibFunc(&f.socks5, lib, "nw_proxy_config_create_socksv5")
	purego.RegisterLibFunc(&f.setCredentials, lib, "nw_proxy_config_set_username_and_password")
	purego.RegisterLibFunc(&f.addExcluded, lib, "nw_proxy_config_add_excluded_domain")
	return f
})

// proxyLoopback are reached directly, as Chromium bypasses them.
var proxyLoopback = []string{"localhost", "127.0.0.1", "::1"}

// SetDataStoreProxy sets the store's proxyConfigurations.
func (a appController) SetDataStoreProxy(store platform.DataStore, cfg platform.ProxyConfig) error {
	var err error
	withPool(func() {
		ds := websiteDataStore(store)
		if legacyStoreProxy(ds, cfg, &err) {
			return // proxy_legacy.go: before macOS 14
		}
		if !sendBool(ds, "respondsToSelector:", uintptr(sel("setProxyConfigurations:"))) {
			err = fmt.Errorf("proxies of web pages need macOS 14: %w", platform.ErrUnsupported)
			return
		}
		if cfg.Mode != platform.ProxyFixed {
			// ProxySystem, and ProxyDirect, which WebKit cannot do.
			send(ds, "setProxyConfigurations:", uintptr(send(class("NSArray"), "array")))
			return
		}
		api := nwProxyAPI()
		if api == nil {
			err = fmt.Errorf("Network.framework has no proxy configurations: %w", platform.ErrUnsupported)
			return
		}
		endpoint := api.endpointCreateHost(cfg.Host, strconv.Itoa(cfg.Port))
		if endpoint == 0 {
			err = fmt.Errorf("invalid proxy %s:%d", cfg.Host, cfg.Port)
			return
		}
		var pc uintptr
		if cfg.Scheme == "socks5" {
			pc = api.socks5(endpoint)
		} else {
			pc = api.httpConnect(endpoint, 0)
		}
		release(id(endpoint))
		if pc == 0 {
			err = fmt.Errorf("Network.framework made no proxy configuration")
			return
		}
		if cfg.Username != "" {
			api.setCredentials(pc, cfg.Username, cfg.Password)
		}
		for _, d := range proxyLoopback {
			api.addExcluded(pc, d)
		}
		send(ds, "setProxyConfigurations:", uintptr(send(class("NSArray"), "arrayWithObject:", pc)))
		release(id(pc))
	})
	return err
}
