//go:build linux && (amd64 || arm64)

package linux

import (
	"fmt"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// Proxies of sessions (mygo.Session.SetProxy): the network proxy
// settings of the store's website data manager (WebKitGTK 2.32), or of its
// web context on older versions. A proxy that asks for credentials asks
// the page's auth handler (the authenticate signal, is_for_proxy).

var (
	proxyOnce                      sync.Once
	webkitNetworkProxySettingsNew  func(uri *byte, ignore unsafe.Pointer) ptr
	webkitNetworkProxySettingsFree func(s ptr)
	webkitManagerSetProxy          func(manager ptr, mode int32, settings ptr)
	webkitContextSetProxy          func(ctx ptr, mode int32, settings ptr)
)

func bindProxy() {
	bind(libWebKit, &webkitNetworkProxySettingsNew, "webkit_network_proxy_settings_new")
	bind(libWebKit, &webkitNetworkProxySettingsFree, "webkit_network_proxy_settings_free")
	bind(libWebKit, &webkitManagerSetProxy, "webkit_website_data_manager_set_network_proxy_settings")
	bind(libWebKit, &webkitContextSetProxy, "webkit_web_context_set_network_proxy_settings")
}

// SetDataStoreProxy sets the network proxy settings of the store.
func (a appController) SetDataStoreProxy(store platform.DataStore, cfg platform.ProxyConfig) error {
	if err := webKit(); err != nil {
		return err
	}
	proxyOnce.Do(bindProxy)
	if webkitManagerSetProxy == nil && webkitContextSetProxy == nil {
		return fmt.Errorf("proxies of web pages need WebKitGTK 2.16: %w", platform.ErrUnsupported)
	}
	ctx := webContext(store)
	mode := int32(0) // WEBKIT_NETWORK_PROXY_MODE_DEFAULT
	var settings ptr
	switch cfg.Mode {
	case platform.ProxyDirect:
		mode = 1 // NO_PROXY
	case platform.ProxyFixed:
		if webkitNetworkProxySettingsNew == nil || webkitNetworkProxySettingsFree == nil {
			return fmt.Errorf("WebKitGTK has no network proxy settings: %w", platform.ErrUnsupported)
		}
		mode = 2 // CUSTOM
		scheme := "http"
		if cfg.Scheme == "socks5" {
			scheme = "socks5"
		}
		host := cfg.Host
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		uri := scheme + "://" + host + ":" + strconv.Itoa(cfg.Port)
		if scheme == "socks5" && cfg.Username != "" {
			// SOCKS5 has no challenge for the auth handler to answer: GIO
			// signs in with the URI's user info.
			uri = scheme + "://" + url.UserPassword(cfg.Username, cfg.Password).String() + "@" + host + ":" + strconv.Itoa(cfg.Port)
		}
		// Loopback, as Chromium; and a tailnet (Tailscale's 100.64.0.0/10,
		// its ULA prefix and MagicDNS names), which only this machine's own
		// route reaches: a proxy would look the name up in public DNS or
		// send 100.x out to the internet.
		ignore := [...]*byte{cs("localhost"), cs("127.0.0.0/8"), cs("::1"),
			cs("100.64.0.0/10"), cs("fd7a:115c:a1e0::/48"), cs("*.ts.net"), nil}
		settings = webkitNetworkProxySettingsNew(cs(uri), unsafe.Pointer(&ignore[0]))
		runtime.KeepAlive(&ignore)
		defer webkitNetworkProxySettingsFree(settings)
	}
	if webkitManagerSetProxy != nil {
		webkitManagerSetProxy(webkitWebContextGetWebsiteDataManager(ctx), mode, settings)
	} else {
		webkitContextSetProxy(ctx, mode, settings)
	}
	return nil
}
