package api

import (
	"context"
	"net/http"
)

// K2UpdateHostPath registers the native app's updater with the server
// (server-patches/k2-update-host.patch): /api/update/{status,check,
// download,install} are then forwarded to url with the token.
const K2UpdateHostPath = "/api/update/native-host"

// K2RegisterUpdateHost registers the app's loopback update endpoint. A
// server without the patch answers 404.
func (c *Client) K2RegisterUpdateHost(ctx context.Context, url, token string) error {
	return c.do(ctx, http.MethodPost, K2UpdateHostPath, map[string]any{"url": url, "token": token}, nil)
}
