package nodebridge

import (
	"context"
	"errors"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TurnAttachments is recordTurnAttachments(thread, message) in Node
// (go-bridge(turn-attachments), electron/go-b88-bridge.ts): the turn's files,
// saved under attachments/ and recorded in their messages' metadata. A
// failure there is returned as an error with its message.
func (c *Client) TurnAttachments(ctx context.Context, thread string, message *string) (any, error) {
	b := jsonx.NewObject()
	b.Set("thread", thread)
	if message != nil {
		b.Set("message", *message)
	}
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/turn-attachments", b)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: turn-attachments: bad answer")
	}
	if e, ok := o.Val("error").(string); ok {
		return nil, errors.New(e)
	}
	return o.Val("attachments"), nil
}
