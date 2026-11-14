package nodebridge

import "context"

// ThreadSync broadcasts {type, data} to /ws/threads through Node's
// broadcastThreadSync, for a Go write whose clients listen there (the
// refs-effect bridge with nothing to invalidate).
func (c *Client) ThreadSync(ctx context.Context, typ string, data any) error {
	return c.RefsEffect(ctx, nil, typ, data)
}
