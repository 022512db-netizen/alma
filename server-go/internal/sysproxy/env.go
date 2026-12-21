package sysproxy

import "strings"

// FromEnv is Chromium's environment reading on Linux
// (ProxyConfigServiceLinux's GetConfigFromEnv): auto_proxy, all_proxy, the
// per-scheme http_proxy and https_proxy, else SOCKS_SERVER; no_proxy is a
// suffix bypass list. A name is read lowercase first, then uppercase.
func FromEnv(getenv func(string) string) Config {
	get := func(k string) string {
		if v := getenv(k); v != "" {
			return v
		}
		return getenv(strings.ToUpper(k))
	}
	var c Config
	if get("auto_proxy") != "" { // a PAC file: evaluated where Alma can (pac.go)
		c.Auto, c.PAC = true, get("auto_proxy")
		return c
	}
	if p := ParseProxy(get("all_proxy"), "http"); p != nil {
		c.Single = p
	} else {
		c.HTTP = ParseProxy(get("http_proxy"), "http")
		c.HTTPS = ParseProxy(get("https_proxy"), "http")
		if c.HTTP == nil && c.HTTPS == nil {
			c.Single = ParseProxy(getenv("SOCKS_SERVER"), "socks5")
		}
	}
	c.Bypass, c.NoImplicit = ParseRules(get("no_proxy"), true)
	return c
}
