package app

import (
	"encoding/json"
	"testing"
)

// The in-app browser follows Alma's proxy unless it has its own; its own
// "direct" is no proxy at all (Reported by jym on Discord).
func TestFxBrowserProxySeparate(t *testing.T) {
	defer fxNetSetProxy(nil)
	set := func(js string) { fxNetSetProxy(json.RawMessage(js)) }

	set(`{"proxy":{"enabled":true,"type":"http","host":"10.0.0.1","port":7890}}`)
	if b := x3BrowserProxyGet(); !b.Enabled || b.Host != "10.0.0.1" || b.Port != 7890 {
		t.Fatalf("no browserProxy: got %+v, want Alma's proxy", b)
	}

	set(`{"proxy":{"enabled":true,"type":"http","host":"10.0.0.1","port":7890},
		"browserProxy":{"custom":false,"type":"socks5","host":"10.0.0.2","port":1080}}`)
	if b := x3BrowserProxyGet(); b.Host != "10.0.0.1" {
		t.Fatalf("custom off: got %+v, want Alma's proxy", b)
	}

	set(`{"proxy":{"enabled":true,"type":"http","host":"10.0.0.1","port":7890},
		"browserProxy":{"custom":true,"type":"socks5","host":"10.0.0.2","port":1080,"username":"u","password":"p"}}`)
	b := x3BrowserProxyGet()
	if !b.Enabled || b.Type != "socks5" || b.Host != "10.0.0.2" || b.Port != 1080 || b.Username != "u" {
		t.Fatalf("custom socks5: got %+v", b)
	}
	if a := fxNetProxyGet(); a.Host != "10.0.0.1" {
		t.Fatalf("Alma's own proxy changed to %+v", a)
	}

	set(`{"proxy":{"enabled":true,"type":"http","host":"10.0.0.1","port":7890},
		"browserProxy":{"custom":true,"type":"direct"}}`)
	if b := x3BrowserProxyGet(); b.Enabled {
		t.Fatalf("custom direct: got %+v, want no proxy", b)
	}

	set(`{"proxy":{"enabled":false},"browserProxy":{"custom":true,"type":"system"}}`)
	if b := x3BrowserProxyGet(); !b.Enabled || b.Type != "system" {
		t.Fatalf("custom system: got %+v", b)
	}
}
