package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ChatSend calls POST /__alma_go/chat-send (B93): one send Go decided
// ({platform, kind, chatId, filePath, caption?}) through Node's live bot.
// The answer is {inactive:true}, {sent:true, messageId?} or
// {failed:true, message?}. No deadline of its own: Node's routes have none
// (a large upload takes as long as it takes).
func (c *Client) ChatSend(ctx context.Context, req *jsonx.Object) (*jsonx.Object, error) {
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/chat-send", req)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: chat-send: bad answer")
	}
	return o, nil
}
