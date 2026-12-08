package server

// G58: a remote MCP server's connect no longer asks Node for its OAuth
// state when the row answers it (mcpoauth.PrepareState, AccessToken).
// At launch the user's remote server without a token woke Node, and the
// MCP connections waited for it, only for Node to read that there is no
// token. A token to refresh and the SDK's auth after a 401 stay Node's.
// Kill switch ALMA_NODE_GEN_LAZY_MCPOAUTH=1.

import (
	"context"
	"database/sql"
	"log"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mcpclient"
	"github.com/yetone/alma/server-go/internal/mcpoauth"
)

// mcpOAuthRows is mcpclient.OAuth with Go answering from mcp_oauth_tokens
// what needs no request, and node for the rest.
type mcpOAuthRows struct {
	node mcpclient.OAuth
	db   func() *sql.DB
	now  func() time.Time
}

// rows is the database while Go answers (nil: Node's; no database yet).
func (o mcpOAuthRows) rows() *sql.DB {
	if !lazyIdleOn("MCPOAUTH") || o.db == nil {
		return nil
	}
	return o.db()
}

// Prepare is handleGoOAuth's 'prepare': refreshTokenIfNeeded, and the
// needs-reauth notification (a log line headless: no window to tell).
func (o mcpOAuthRows) Prepare(ctx context.Context, name, url string) {
	if db := o.rows(); db != nil {
		if r, ok := mcpoauth.PrepareState(db, name, o.now()); ok {
			if r == "needs_reauth" {
				log.Printf("[MCP:%s] OAuth token needs re-authorization, notifying UI", name)
				log.Printf("[MCP OAuth] Notifying renderer that %s (%s) needs re-authorization", name, name)
			}
			return
		}
	}
	o.node.Prepare(ctx, name, url)
}

// AccessToken is handleGoOAuth's 'tokens'.
func (o mcpOAuthRows) AccessToken(ctx context.Context, name, url string) (string, error) {
	if db := o.rows(); db != nil {
		if t, ok := mcpoauth.AccessToken(db, name); ok {
			return t, nil
		}
	}
	return o.node.AccessToken(ctx, name, url)
}

// Auth is handleGoOAuth's 'auth': the SDK's flow, Node's.
func (o mcpOAuthRows) Auth(ctx context.Context, name, url string, headers *jsonx.Object, resourceMetadataURL, scope string) (string, error) {
	return o.node.Auth(ctx, name, url, headers, resourceMetadataURL, scope)
}

// migrateOAuth is mcpservers' MigrateOAuth: Node's migrateMCPOAuthToken,
// skipped when the source has no row (a server added without signing in
// first), which leaves nothing to move.
func (o mcpOAuthRows) migrateOAuth(node func(context.Context, string, string) error) func(context.Context, string, string) error {
	return func(ctx context.Context, from, to string) error {
		if db := o.rows(); db != nil {
			if has, ok := mcpoauth.HasRow(db, from); ok && !has {
				return nil
			}
		}
		return node(ctx, from, to)
	}
}
