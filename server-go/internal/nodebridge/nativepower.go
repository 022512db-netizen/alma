package nodebridge

import "context"

// NativePower posts one power-feed update (internal/nativepower) to Node's
// POST /api/native-power: what the native app said while Node was idle.
func (c *Client) NativePower(ctx context.Context, body []byte) error {
	return c.postBytes(ctx, "/api/native-power", body)
}
