package sysproxy

import "strings"

// WinInet is the current user's Internet Settings (ProxyEnable,
// ProxyServer, ProxyOverride, AutoConfigURL).
type WinInet struct {
	Enable     bool
	Server     string
	Override   string
	AutoConfig string
}

// FromWinInet is Chromium's ProxyConfigServiceWin reading of them:
// ProxyServer is a server list (ProxyRules::ParseFromString), either one
// for every scheme or "scheme=host:port" entries; ProxyOverride is a
// bypass list.
func FromWinInet(w WinInet) Config {
	var c Config
	if w.Enable && strings.TrimSpace(w.Server) != "" {
		c = parseServerList(w.Server)
		c.Bypass, c.NoImplicit = ParseRules(w.Override, false)
	}
	c.Auto = strings.TrimSpace(w.AutoConfig) != ""
	c.PAC = strings.TrimSpace(w.AutoConfig)
	return c
}

func parseServerList(list string) Config {
	var c Config
	perScheme := false
	for _, entry := range strings.Split(list, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		scheme, servers, ok := strings.Cut(entry, "=")
		if !ok {
			if perScheme {
				continue
			}
			return Config{Single: first(entry, "http")}
		}
		perScheme = true
		switch strings.ToLower(strings.TrimSpace(scheme)) {
		case "http":
			c.HTTP = first(servers, "http")
		case "https":
			c.HTTPS = first(servers, "http")
		case "socks":
			c.Fallback = first(servers, "socks4")
		}
	}
	return c
}

// first is a list's first proxy that parses.
func first(list, def string) *Proxy {
	for _, s := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if p := ParseProxy(s, def); p != nil {
			return p
		}
	}
	return nil
}
