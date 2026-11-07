package api

import "context"

// Gd1PatchRemoteLaunch is POST /api/remote-launch (server-patches/
// gd1-remote-launch.patch): APIServer.patchRemoteLaunch, which also writes
// the server-owned lastHostId / lastWindow that PUT /api/settings keeps.
func (c *Client) Gd1PatchRemoteLaunch(ctx context.Context, patch map[string]any) error {
	return c.do(ctx, "POST", "/api/remote-launch", patch, nil)
}
