package app

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestPLRegistryProxy(t *testing.T) {
	old := plSystemProxy
	t.Cleanup(func() { plSystemProxy = old })
	sys := &url.URL{Scheme: "http", Host: "127.0.0.1:7897"}
	asked := 0
	plSystemProxy = func(*http.Request) (*url.URL, error) { asked++; return sys, nil }
	req := &http.Request{URL: &url.URL{Scheme: "https", Host: "raw.githubusercontent.com", Path: "/x"}, Header: http.Header{}}

	// No proxy in Settings → Network: the system's.
	off := herdr.RemoteProxySettings{Type: "http", Host: "proxy.example.invalid", Port: 8080}
	u, err := plRegistryProxy(func() herdr.RemoteProxySettings { return off })(req)
	if err != nil || u == nil || u.String() != sys.String() || asked != 1 {
		t.Fatalf("off: %v %v asked=%d", u, err, asked)
	}

	// The configured proxy.
	on := off
	on.Enabled = true
	u, err = plRegistryProxy(func() herdr.RemoteProxySettings { return on })(req)
	if err != nil || u == nil || u.Host != "proxy.example.invalid:8080" || asked != 1 {
		t.Fatalf("on: %v %v asked=%d", u, err, asked)
	}

}
