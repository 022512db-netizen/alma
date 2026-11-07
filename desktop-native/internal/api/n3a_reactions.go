package api

import (
	"context"
	"net/http"
	"net/url"
)

// N3aSetMessageReaction is chatApiClient.setMessageReaction: POST
// /api/messages/:id/reactions {emoji, op} with op "add" or "remove". The
// server echoes the row back as message_updated as well.
func (c *Client) N3aSetMessageReaction(ctx context.Context, messageID, emoji, op string) error {
	return c.do(ctx, http.MethodPost, "/api/messages/"+url.PathEscape(messageID)+"/reactions",
		map[string]any{"emoji": emoji, "op": op}, nil)
}
