package nodebridge

import (
	"context"
	"errors"
	"net/http"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The MCP connections live in the Go server (internal/mcpclient). Node keeps
// a read-only copy of their state for its AI tool set (mcp-state), relays
// the resource events to /ws/mcp-resources (mcp-event), and keeps the OAuth
// provider: tokens are safeStorage-encrypted and the PKCE state of a
// running authorization is in its memory (mcp-oauth).

// MCPState hands Node the current connection state.
func (c *Client) MCPState(ctx context.Context, state *jsonx.Object) error {
	if c.idle() {
		return nil // Node's mcp client pulls the state when it starts (goCall initialize)
	}
	return c.post(ctx, "/__alma_go/mcp-state", state)
}

// MCPEvent hands Node a resources_changed / resource_updated event.
func (c *Client) MCPEvent(ctx context.Context, typ string, data *jsonx.Object) error {
	if c.idle() {
		return nil // no Node listener exists to relay it
	}
	b := jsonx.NewObject()
	b.Set("type", typ)
	b.Set("data", data)
	return c.post(ctx, "/__alma_go/mcp-event", b)
}

// MCPMigrateOAuth is databaseService.migrateMCPOAuthToken(from, to).
func (c *Client) MCPMigrateOAuth(ctx context.Context, from, to string) error {
	b := jsonx.NewObject()
	b.Set("op", "migrate")
	b.Set("from", from)
	b.Set("to", to)
	_, err := c.oauthCall(ctx, b)
	return err
}

// oauthCall runs one mcp-oauth op. An authorization can wait on the
// network for a while, so the 10s client timeout does not apply (ctx does).
func (c *Client) oauthCall(ctx context.Context, b *jsonx.Object) (*jsonx.Object, error) {
	nc := &Client{Addr: c.Addr, Secret: c.Secret, HTTP: &http.Client{Transport: c.HTTP.Transport}}
	v, err := nc.call(ctx, "/__alma_go/mcp-oauth", b)
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, errors.New("nodebridge: mcp-oauth: bad answer")
	}
	if e, ok := o.Val("error").(string); ok {
		return nil, errors.New(e)
	}
	return o, nil
}

// MCPOAuth is mcpclient.OAuth over the bridge.
type MCPOAuth struct{ C *Client }

func oauthReq(op, name, url string) *jsonx.Object {
	b := jsonx.NewObject()
	b.Set("op", op)
	b.Set("name", name)
	b.Set("url", url)
	return b
}

// Prepare is refreshTokenIfNeeded (plus notifyNeedsReauth).
func (o MCPOAuth) Prepare(ctx context.Context, name, url string) {
	_, _ = o.C.oauthCall(ctx, oauthReq("prepare", name, url))
}

// AccessToken is authProvider.tokens()?.access_token.
func (o MCPOAuth) AccessToken(ctx context.Context, name, url string) (string, error) {
	r, err := o.C.oauthCall(ctx, oauthReq("tokens", name, url))
	if err != nil {
		return "", err
	}
	s, _ := r.Val("token").(string)
	return s, nil
}

// Auth is the SDK's auth(authProvider, …).
func (o MCPOAuth) Auth(ctx context.Context, name, url string, headers *jsonx.Object, resourceMetadataURL, scope string) (string, error) {
	b := oauthReq("auth", name, url)
	if headers != nil {
		b.Set("headers", headers)
	}
	if resourceMetadataURL != "" {
		b.Set("resourceMetadataUrl", resourceMetadataURL)
	}
	if scope != "" {
		b.Set("scope", scope)
	}
	r, err := o.C.oauthCall(ctx, b)
	if err != nil {
		return "", err
	}
	s, _ := r.Val("result").(string)
	return s, nil
}
