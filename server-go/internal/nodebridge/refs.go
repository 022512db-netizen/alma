package nodebridge

import (
	"context"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// RefsEffect runs Node's in-memory follow-ups of a references write the Go
// server made (POST /__alma_go/refs-effect, go-bridge(refs) in
// electron/server.ts): invalidate, when non-nil, drops resolve-cache
// entries starting with it ("" drops them all); typ, when set, is
// broadcast to /ws/threads through broadcastThreadSync with data.
func (c *Client) RefsEffect(ctx context.Context, invalidate *string, typ string, data any) error {
	b := jsonx.NewObject()
	if invalidate != nil {
		b.Set("invalidate", *invalidate)
	}
	if typ != "" {
		ev := jsonx.NewObject()
		ev.Set("type", typ)
		ev.Set("data", data)
		b.Set("broadcast", ev)
	}
	return c.post(ctx, "/__alma_go/refs-effect", b)
}
