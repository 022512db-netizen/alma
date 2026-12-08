package api

import (
	"context"
	"net/url"
)

// ActivateThread is chatApiClient.activateThread (POST
// /api/threads/:id/activate): the server loads the thread's plugins,
// skills and run state as its conversation opens.
func (c *Client) ActivateThread(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/api/threads/"+url.PathEscape(id)+"/activate", nil, nil)
}

// MarkThreadRead is POST /api/threads/:id/read: a chat read here is read
// on the other devices (thread_read), and metadata.readAt keeps it for
// one that was away.
func (c *Client) MarkThreadRead(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/api/threads/"+url.PathEscape(id)+"/read", map[string]any{}, nil)
}
