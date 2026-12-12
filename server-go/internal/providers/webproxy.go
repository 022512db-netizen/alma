package providers

import "strings"

// ParsedProxy is a proxy named by a URL: Settings → Web Search's own proxy
// (Discord: xinmm), which the web tools use in place of Settings →
// Network's.
type ParsedProxy struct {
	p proxySettings
}

// Scheme is "http", "https" or "socks5".
func (x ParsedProxy) Scheme() string   { return x.p.Type }
func (x ParsedProxy) Host() string     { return x.p.Host }
func (x ParsedProxy) Port() int        { return x.p.Port }
func (x ParsedProxy) Username() string { return x.p.Username }
func (x ParsedProxy) Password() string { return x.p.Password }

// ParseProxy reads a proxy URL as people write one: http://127.0.0.1:7890,
// socks5://user:pass@host:1080, or a bare host:port (HTTP). "socks5h" and
// "socks" are SOCKS5. Anything else, and "", names no proxy.
func ParseProxy(raw string) (ParsedProxy, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ParsedProxy{}, false
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	scheme, rest, _ := strings.Cut(raw, "://")
	switch strings.ToLower(scheme) {
	case "http", "https":
		scheme = strings.ToLower(scheme)
	case "socks5", "socks5h", "socks":
		scheme = "socks5"
	default:
		return ParsedProxy{}, false
	}
	p, ok := proxySettingsFromURI(scheme + "://" + strings.TrimRight(rest, "/"))
	if !ok || p.Host == "" || p.Port <= 0 || p.Port > 65535 {
		return ParsedProxy{}, false
	}
	return ParsedProxy{p: p}, true
}
