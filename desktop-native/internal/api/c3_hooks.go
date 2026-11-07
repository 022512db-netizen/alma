package api

import (
	"context"
	"net/http"
)

// C3WillQuit is POST /api/hooks/app-will-quit's answer
// (server-patches/c3-will-quit.patch): how many app.willQuit hooks ran and
// whether one cancelled the quit.
type C3WillQuit struct {
	Hooks  int  `json:"hooks"`
	Cancel bool `json:"cancel"`
}

// C3AppWillQuit runs the server's app.willQuit hooks (bounded to 3s there).
func (c *Client) C3AppWillQuit(ctx context.Context) (C3WillQuit, error) {
	var out C3WillQuit
	err := c.do(ctx, http.MethodPost, "/api/hooks/app-will-quit", map[string]any{}, &out)
	return out, err
}
