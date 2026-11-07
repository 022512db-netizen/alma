package api

import "context"

// SyncDo is a plain request for the settings/providers socket handlers
// (app/sync_ws.go), whose follow-ups (plugin reload, thread activate) have
// no typed method.
func (c *Client) SyncDo(ctx context.Context, method, path string, body, out any) error {
	return c.do(ctx, method, path, body, out)
}
