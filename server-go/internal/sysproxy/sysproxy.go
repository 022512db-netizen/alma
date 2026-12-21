// Package sysproxy reads the operating system's proxy settings, which
// network.proxy type "system" follows (G359).
//
// Node asked Chromium (session.resolveProxy) for them, but the headless
// alma-server has no Chromium: its shim answered "DIRECT" for every URL,
// so "Follow system proxy" went direct in the native app, and every Go
// fetch under it woke Node to hear that. Go now reads the settings the way
// Chromium's proxy config services do (macOS: the SystemConfiguration
// proxies, scutil --proxy; Windows: WinINet's ProxyEnable, ProxyServer
// and ProxyOverride; Linux: the proxy environment variables) and applies
// them as its ProxyConfig rules do, and Node asks Go. A PAC file is
// evaluated on macOS (pac.go); elsewhere, and for auto-discovery, the
// manual rules are used, as Chromium does when the script fails, else
// direct.
package sysproxy

import (
	"context"
	"log"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Proxy is one proxy server: scheme http, https or socks5.
type Proxy struct {
	Scheme string
	Host   string
	Port   int
}

// URI is the proxy as Node's parseResolvedProxy writes it.
func (p Proxy) URI() string {
	host := p.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return p.Scheme + "://" + host + ":" + strconv.Itoa(p.Port)
}

// Config is the system's proxy rules (Chromium's ProxyConfig::ProxyRules).
type Config struct {
	Single   *Proxy // every scheme (a bare server list, all_proxy)
	HTTP     *Proxy
	HTTPS    *Proxy
	Fallback *Proxy // a scheme without its own (SOCKS)
	Bypass   []Rule
	// NoImplicit is "<-loopback>": localhost and link-local addresses are
	// not bypassed on their own.
	NoImplicit bool
	// Auto is a PAC file or auto-discovery.
	Auto bool
	// PAC is the PAC file's URL, evaluated where the OS gives Alma a
	// JavaScript engine (pac.go); auto-discovery alone is not.
	PAC string
}

// Rule is one bypass rule (ProxyBypassRules).
type Rule struct {
	Scheme string // "" any
	Host   string // glob, lowercase
	Port   int    // 0 any
	Local  bool   // <local>: a name without a dot
	Net    *net.IPNet
}

func defaultPort(scheme string) int {
	switch scheme {
	case "https", "wss":
		return 443
	case "socks4", "socks5", "socks":
		return 1080
	}
	return 80
}

// ParseRules reads a bypass list (ProxyBypassRules::ParseFromString):
// entries split at commas, semicolons and spaces. suffix is Linux's
// no_proxy format, where "example.com" also matches "www.example.com".
func ParseRules(list string, suffix bool) (rules []Rule, noImplicit bool) {
	for _, raw := range strings.FieldsFunc(list, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	}) {
		r, ok, noImp := parseRule(raw, suffix)
		if noImp {
			noImplicit = true
		}
		if ok {
			rules = append(rules, r)
		}
	}
	return rules, noImplicit
}

func parseRule(raw string, suffix bool) (r Rule, ok, noImplicit bool) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return r, false, false
	}
	switch raw {
	case "<local>":
		return Rule{Local: true}, true, false
	case "<-loopback>":
		return r, false, true
	}
	if i := strings.Index(raw, "://"); i >= 0 {
		r.Scheme, raw = raw[:i], raw[i+3:]
	}
	if strings.Contains(raw, "/") {
		_, n, err := net.ParseCIDR(padCIDR(raw))
		if err != nil {
			return r, false, false
		}
		r.Net = n
		return r, true, false
	}
	if h, p, err := net.SplitHostPort(raw); err == nil && net.ParseIP(h) != nil {
		port, err := strconv.Atoi(p)
		if err != nil {
			return r, false, false
		}
		r.Host, r.Port = net.ParseIP(h).String(), port
		return r, true, false
	}
	if ip := net.ParseIP(strings.Trim(raw, "[]")); ip != nil {
		r.Host = ip.String()
		return r, true, false
	}
	if i := strings.LastIndex(raw, ":"); i >= 0 {
		port, err := strconv.Atoi(raw[i+1:])
		if err != nil {
			return r, false, false
		}
		r.Port, raw = port, raw[:i]
	}
	if strings.HasPrefix(raw, ".") || (suffix && !strings.HasPrefix(raw, "*")) {
		raw = "*" + raw
	}
	r.Host = raw
	return r, raw != "", false
}

// padCIDR fills a short IPv4 prefix (macOS lists "169.254/16").
func padCIDR(s string) string {
	ip, bits, ok := strings.Cut(s, "/")
	if strings.Contains(ip, ":") || strings.Count(ip, ".") >= 3 || !ok {
		return s
	}
	for strings.Count(ip, ".") < 3 {
		ip += ".0"
	}
	return ip + "/" + bits
}

func (r Rule) matches(scheme, host string, port int) bool {
	if r.Scheme != "" && r.Scheme != scheme {
		return false
	}
	if r.Port != 0 && r.Port != port {
		return false
	}
	ip := net.ParseIP(host)
	switch {
	case r.Local:
		return ip == nil && !strings.Contains(host, ".")
	case r.Net != nil:
		return ip != nil && r.Net.Contains(ip)
	case ip != nil && net.ParseIP(r.Host) != nil:
		return ip.Equal(net.ParseIP(r.Host))
	}
	return glob(r.Host, host)
}

// glob is MatchPattern: * any run, ? one character.
func glob(pattern, s string) bool {
	for len(pattern) > 0 {
		switch pattern[0] {
		case '*':
			for len(pattern) > 0 && pattern[0] == '*' {
				pattern = pattern[1:]
			}
			if pattern == "" {
				return true
			}
			for i := 0; i <= len(s); i++ {
				if glob(pattern, s[i:]) {
					return true
				}
			}
			return false
		case '?':
			if s == "" {
				return false
			}
			pattern, s = pattern[1:], s[1:]
		default:
			if s == "" || s[0] != pattern[0] {
				return false
			}
			pattern, s = pattern[1:], s[1:]
		}
	}
	return s == ""
}

// implicit is Chromium's own bypass: localhost names, loopback and
// link-local addresses.
func implicit(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsLinkLocalUnicast())
}

// For is the proxy for target, or "" to go direct.
func (c Config) For(target string) string {
	u, err := url.Parse(target)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "ws":
		scheme = "http"
	case "wss":
		scheme = "https"
	}
	host := strings.ToLower(u.Hostname())
	port := defaultPort(scheme)
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	}
	if !c.NoImplicit && implicit(host) {
		return ""
	}
	for _, r := range c.Bypass {
		if r.matches(scheme, host, port) {
			return ""
		}
	}
	p := c.Single
	if p == nil {
		switch scheme {
		case "http":
			p = c.HTTP
		case "https":
			p = c.HTTPS
		}
	}
	if p == nil {
		p = c.Fallback
	}
	if p == nil {
		return ""
	}
	return p.URI()
}

// ParseProxy reads one proxy server ("[scheme://]host[:port]") as
// ProxyUriToProxyServer does, def the scheme when none is given; a SOCKS
// one comes out socks5, as Node's parseResolvedProxy reads Chromium's.
func ParseProxy(s, def string) *Proxy {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	scheme := def
	if i := strings.Index(s, "://"); i >= 0 {
		scheme, s = strings.ToLower(s[:i]), s[i+3:]
	}
	s = strings.TrimSuffix(s, "/")
	switch scheme {
	case "http", "https":
	case "socks", "socks4", "socks4a", "socks5", "socks5h":
		scheme = "socks5"
	default:
		return nil
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	host, port := s, defaultPort(scheme)
	if h, p, err := net.SplitHostPort(s); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			return nil
		}
		host, port = h, n
	} else if strings.Count(s, ":") == 1 {
		return nil
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return nil
	}
	return &Proxy{Scheme: scheme, Host: host, Port: port}
}

// Resolver answers the system proxy for a URL from the settings, read
// again after TTL (Node's SYSTEM_PROXY_TTL_MS, 30s).
type Resolver struct {
	Load func(ctx context.Context) (Config, error) // nil: the OS's (Load)
	TTL  time.Duration
	Now  func() time.Time

	// PAC and FetchPAC evaluate and read a PAC file; nil, the OS's.
	PAC      EvalPAC
	FetchPAC func(ctx context.Context, url string) (string, error)

	mu     sync.Mutex
	cfg    Config
	at     time.Time
	have   bool
	logged string

	pacMu     sync.Mutex
	pacURL    string
	pacAt     time.Time
	pacScript string
	pacHits   map[string]pacHit
	noteMu    sync.Mutex
	pacLogged string
}

func (r *Resolver) clock() (time.Time, time.Duration) {
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	ttl := r.TTL
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	return now(), ttl
}

// Resolve is the proxy URI for target, "" to go direct.
func (r *Resolver) Resolve(ctx context.Context, target string) (string, error) {
	cfg := r.config(ctx)
	if cfg.PAC != "" {
		if uri, ok := r.pac(ctx, cfg.PAC, target); ok {
			return uri, nil
		}
	}
	return cfg.For(target), nil
}

func (r *Resolver) canPAC() bool { return r.PAC != nil || evalPAC != nil }

func (r *Resolver) config(ctx context.Context) Config {
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	ttl := r.TTL
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.have && now().Sub(r.at) < ttl {
		return r.cfg
	}
	load := r.Load
	if load == nil {
		load = Load
	}
	cfg, err := load(ctx)
	note := ""
	switch {
	case err != nil:
		cfg, note = Config{}, "unreadable, going direct"
	case cfg.PAC != "" && r.canPAC():
		note = "a PAC file (" + cfg.PAC + "), evaluated"
	case cfg.Auto && cfg.Single == nil && cfg.HTTP == nil && cfg.HTTPS == nil && cfg.Fallback == nil:
		note = "a PAC file or auto-discovery, not evaluated: going direct"
	case cfg.Auto:
		note = "a PAC file or auto-discovery, not evaluated: its manual proxies are used"
	}
	if note != "" && note != r.logged {
		log.Printf("[sysproxy] the system proxy is %s", note)
	}
	r.logged = note
	r.cfg, r.at, r.have = cfg, now(), true
	return cfg
}
