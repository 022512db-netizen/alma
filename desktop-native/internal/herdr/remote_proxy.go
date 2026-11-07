package herdr

import (
	"net"
	"net/http"
	"net/url"
	"strconv"

	"github.com/egoist/mygo/netproxy"
)

// RemoteProxySettings is settings.network.proxy, normalized as
// normalizeProxySettings does (electron/network.ts).
type RemoteProxySettings struct {
	Enabled            bool
	Type               string // http, https, socks5, system
	Host               string
	Port               int
	Username, Password string
}

// RemoteProxyFunc is getProxyNodeAgent for the relay socket: the app's
// own proxy setting, read at each dial. Off, the socket goes direct (ws
// with no agent ignores the environment); "system" asks the OS for the
// URL's proxy (netproxy: CFNetwork, WinHTTP, GIO, PAC); http, https and
// socks5 go through host:port with the credentials, as
// createProxyNodeAgent builds them. get nil is off.
func RemoteProxyFunc(get func() RemoteProxySettings) func(*http.Request) (*url.URL, error) {
	return func(req *http.Request) (*url.URL, error) {
		if get == nil {
			return nil, nil
		}
		s := get()
		if !s.Enabled {
			return nil, nil
		}
		if s.Type == "system" {
			return netproxy.Proxy(req)
		}
		return RemoteProxyURL(s), nil
	}
}

// RemoteProxyURL is the proxy's URL (buildProxyUrl / the socks5 one), nil
// without a host or port.
func RemoteProxyURL(s RemoteProxySettings) *url.URL {
	if !s.Enabled || s.Host == "" || s.Port <= 0 {
		return nil
	}
	scheme := "http"
	switch s.Type {
	case "https":
		scheme = "https"
	case "socks5":
		scheme = "socks5"
	}
	u := &url.URL{Scheme: scheme, Host: net.JoinHostPort(s.Host, strconv.Itoa(s.Port))}
	if s.Username != "" {
		u.User = url.UserPassword(s.Username, s.Password)
	}
	return u
}
