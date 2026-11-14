package nodebridge

import (
	"context"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ToolCookiesWritten drops Node's in-memory tool cookie jar after the Go
// server rewrote tool-cookies.json, so headless WebFetch reads the new file.
func (c *Client) ToolCookiesWritten(ctx context.Context) error {
	return c.post(ctx, "/__alma_go/tool-cookies", jsonx.NewObject())
}
