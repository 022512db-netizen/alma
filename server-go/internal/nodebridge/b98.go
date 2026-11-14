package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// CaptureHost mirrors the window-capture host into Node's registry
// (electron/go-b98-bridge.ts): "set" registers url/token there, "drop"
// forgets it if it is still that host.
func (c *Client) CaptureHost(ctx context.Context, op, url, token string) error {
	if op != "set" && op != "drop" {
		return fmt.Errorf("nodebridge: unknown capture-host op %q", op)
	}
	b := jsonx.NewObject()
	b.Set("op", op)
	b.Set("url", url)
	b.Set("token", token)
	v, err := c.call(ctx, "/__alma_go/capture-host", b)
	if err != nil {
		return err
	}
	if o, _ := jsonx.AsObject(v); o == nil || o.Val("ok") != true {
		return fmt.Errorf("nodebridge: capture-host %s refused", op)
	}
	return nil
}
