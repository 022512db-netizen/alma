package mcpoauth

// G163: a remote MCP server's connection-time OAuth, in Go. G58 answered
// the calls that need no request; a token to refresh (connect's
// refreshTokenIfNeeded) and the SDK's auth after a 401 still woke Node,
// so a signed-in server whose token had run out kept Node from staying
// idle at launch. Both run here now, on a provider of their own that is
// never interactive, as Node's connections were (a REDIRECT throws
// instead of opening the browser).

import (
	"context"
	"log"
	"strconv"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// headersKey carries a connection's configured headers to fetch.
type headersKey struct{}

// connProvider is getProviderForServer for connections: interactive mode
// stays off.
func (m *Manager) connProvider(serverID string) *provider {
	m.init()
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.conn[serverID]
	if p == nil {
		p = &provider{m: m, serverID: serverID, quiet: true}
		m.conn[serverID] = p
	}
	return p
}

// clearError is mcpOAuthManager.clearError.
func (m *Manager) clearError(serverID string) error {
	return m.store.update(serverID, []col{{"last_error", nil}, {"last_error_at", nil}})
}

// Refresh is refreshTokenIfNeeded past PrepareState's "refresh": the SDK's
// auth with the stored refresh token. It answers "refreshed", "valid" or
// "needs_reauth" with Node's logs; ok=false for a URL Go does not read
// as WHATWG does (Node's, then).
func (m *Manager) Refresh(ctx context.Context, serverID, serverURL string) (string, bool) {
	u, ok := parseURL(serverURL)
	if !ok {
		return "", false
	}
	p := m.connProvider(serverID)
	if m.DB != nil {
		if _, _, exp, ok, err := tokenRow(m.DB(), serverID); err == nil && ok {
			left := exp - float64(time.Now().Unix())
			log.Printf("[MCP OAuth:%s] Token expired or expiring soon (%ss left), attempting refresh...", serverID, strconv.FormatFloat(left, 'f', -1, 64))
		}
	}
	res, err := m.auth(ctx, p, u, authOpts{})
	if err == nil {
		if res == "AUTHORIZED" {
			log.Printf("[MCP OAuth:%s] Token refreshed successfully", serverID)
			_ = m.clearError(serverID)
			return "refreshed", true
		}
		log.Printf("[MCP OAuth:%s] Token refresh requires re-authorization (refresh token may be expired)", serverID)
		return "needs_reauth", true
	}
	msg := err.Error()
	switch code := oauthCode(err); code {
	case "invalid_grant":
		log.Printf("[MCP OAuth:%s] Refresh token invalid/expired: %s", serverID, msg)
		_ = m.recordError(serverID, "Refresh token expired. Please re-authorize.")
		return "needs_reauth", true
	case "invalid_client":
		log.Printf("[MCP OAuth:%s] Client credentials invalid: %s", serverID, msg)
		_ = m.recordError(serverID, "Client credentials invalid. Please re-authorize.")
		return "needs_reauth", true
	case "server_error":
		log.Printf("[MCP OAuth:%s] Server error during refresh (may be temporary): %s", serverID, msg)
		return "valid", true
	case "":
		log.Printf("[MCP OAuth:%s] Transient error during refresh: %s", serverID, msg)
		return "valid", true
	}
	log.Printf("[MCP OAuth:%s] OAuth error: %s", serverID, msg)
	_ = m.recordError(serverID, msg)
	return "needs_reauth", true
}

// ConnAuth is handleGoOAuth's 'auth': the SDK's auth after a 401, with the
// connection's headers on every request it makes. It answers "AUTHORIZED"
// or the error auth threw (a REDIRECT throws: not interactive). ok=false
// for a URL Go does not read as WHATWG does.
func (m *Manager) ConnAuth(ctx context.Context, serverID, serverURL string, headers *jsonx.Object, resourceMetadataURL, scope string) (res string, ok bool, err error) {
	u, ok := parseURL(serverURL)
	if !ok {
		return "", false, nil
	}
	opt := authOpts{scope: scope}
	if resourceMetadataURL != "" {
		mu, ok := parseURL(resourceMetadataURL)
		if !ok {
			return "", false, nil
		}
		opt.metaURL = mu.href()
	}
	if headers != nil {
		var h [][2]string
		for _, k := range headers.Keys() {
			v := headers.Val(k)
			s, isStr := v.(string)
			if !isStr {
				s = jsonx.ToString(v)
			}
			h = append(h, [2]string{k, s})
		}
		ctx = context.WithValue(ctx, headersKey{}, h)
	}
	res, err = m.auth(ctx, m.connProvider(serverID), u, opt)
	return res, true, err
}
