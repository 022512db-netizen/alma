package app

import (
	"encoding/json"
	"strconv"
	"sync/atomic"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The herdr relay socket goes through the app's own proxy setting, as
// origin's getProxyNodeAgent sends it (mobile-relay-client.ts,
// ws-proxy-patch.ts). loadSettings hands settings.network over on every
// load and settings_updated; the relay reads it at each dial.

var fxNetProxy atomic.Pointer[herdr.RemoteProxySettings]

func fxNetProxyGet() herdr.RemoteProxySettings {
	if p := fxNetProxy.Load(); p != nil {
		return *p
	}
	return herdr.RemoteProxySettings{}
}

// fxNetSetProxy takes settings.network, normalized as
// normalizeProxySettings does.
func fxNetSetProxy(network json.RawMessage) {
	var n struct {
		Proxy        map[string]any `json:"proxy"`
		BrowserProxy map[string]any `json:"browserProxy"`
	}
	_ = json.Unmarshal(network, &n)
	s := fxNormProxy(n.Proxy)
	fxNetProxy.Store(&s)
	fxBrowserProxy.Store(fxNormBrowserProxy(n.BrowserProxy))
}

// The in-app browser's own proxy, network.browserProxy: with custom on, the
// web views browse through it rather than through Alma's (Reported by jym
// on Discord: a proxy for the model APIs and another for browsing). Its
// type "direct" is no proxy.
var fxBrowserProxy atomic.Pointer[herdr.RemoteProxySettings]

func fxNormBrowserProxy(m map[string]any) *herdr.RemoteProxySettings {
	if c, _ := m["custom"].(bool); !c {
		return nil
	}
	s := fxNormProxy(m)
	s.Enabled = m["type"] != "direct"
	return &s
}

// x3BrowserProxyGet is the proxy the in-app browser goes through: its own
// when one is set, otherwise Settings → Network's.
func x3BrowserProxyGet() herdr.RemoteProxySettings {
	if p := fxBrowserProxy.Load(); p != nil {
		return *p
	}
	return fxNetProxyGet()
}

func fxNormProxy(m map[string]any) herdr.RemoteProxySettings {
	s := herdr.RemoteProxySettings{Type: "http", Port: 8080}
	if m == nil {
		return s
	}
	switch v := m["enabled"].(type) {
	case bool:
		s.Enabled = v
	case float64:
		s.Enabled = v != 0
	case string:
		s.Enabled = v != ""
	}
	if t, _ := m["type"].(string); t == "https" || t == "socks5" || t == "system" {
		s.Type = t
	}
	s.Host, _ = m["host"].(string)
	// clamp(Number(port), 1, 65535) || 8080
	port, ok := 0.0, false
	switch v := m["port"].(type) {
	case float64:
		port, ok = v, true
	case string:
		f, err := strconv.ParseFloat(v, 64)
		port, ok = f, err == nil || v == ""
	case nil:
		ok = false
	}
	if ok {
		s.Port = int(max(1, min(port, 65535)))
	}
	s.Username, _ = m["username"].(string)
	s.Password, _ = m["password"].(string)
	return s
}
