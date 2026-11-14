package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// PendingSendVoice calls POST /__alma_go/voice-pending (B97): the pending
// send_voice callback of the Telegram turn in flight. The answer is
// {success: bool} or {threw: String(e)}. No deadline of its own: the
// callback synthesizes and uploads.
func (c *Client) PendingSendVoice(ctx context.Context, text string) (*jsonx.Object, error) {
	b := jsonx.NewObject()
	b.Set("text", text)
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/voice-pending", b)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: voice-pending: bad answer")
	}
	return o, nil
}
