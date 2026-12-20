package providers

import (
	"context"
	"database/sql"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// InstallProxyURL is the proxy an installer download goes through, as a
// URI ("" direct): Settings → Network's proxy when one is set up, else the
// process environment's, else the operating system's (system answers for
// target, nil or an error is direct).
//
// Herdr's agent installers fetch chatgpt.com, claude.ai and GitHub, which
// many people reach only through a proxy set as the system's. Go's client
// and the script's curl read the environment alone, so an Alma started
// from Finder went direct, met a poisoned address and timed out while chat
// worked (Discord: JoeyBase). The system proxy comes in even when Settings
// → Network has none, as the plugin registry's fetch does (G406).
func InstallProxyURL(ctx context.Context, db *sql.DB, target string, system func(context.Context, string) (string, error)) string {
	if db != nil {
		p := loadNetSettings(ctx, db).Proxy
		if p.Enabled && p.Type != "system" && p.Host != "" && p.Port > 0 {
			return proxySettingsURI(p)
		}
	}
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil); err == nil {
		if u, err := http.ProxyFromEnvironment(req); err == nil && u != nil {
			return u.String()
		}
	}
	if system == nil {
		return ""
	}
	uri, err := system(ctx, target)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(uri)
}

// proxySettingsURI writes a set-up proxy as a URI, credentials included.
func proxySettingsURI(p proxySettings) string {
	scheme := p.Type
	if scheme != "https" && scheme != "socks5" {
		scheme = "http"
	}
	u := url.URL{Scheme: scheme, Host: net.JoinHostPort(strings.TrimSuffix(strings.TrimPrefix(p.Host, "["), "]"), strconv.Itoa(p.Port))}
	if p.Username != "" {
		u.User = url.UserPassword(p.Username, p.Password)
	}
	return u.String()
}
