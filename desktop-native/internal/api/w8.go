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
