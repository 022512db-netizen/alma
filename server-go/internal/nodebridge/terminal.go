package nodebridge

import "context"

// Terminal runs one op of Node's side of the Go terminal sessions (POST
// /__alma_go/terminal, electron/goTerminalBridge.ts): spec (a workspace's
// shell, env and cwd, or a remote host's ssh), created and ended (Node's
// mirror of the sessions and its thread broadcasts).
func (c *Client) Terminal(ctx context.Context, body any) (any, error) {
	return c.call(ctx, "/__alma_go/terminal", body)
}
