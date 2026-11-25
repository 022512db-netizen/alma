package api

// Recently Deleted: a deleted thread is kept for 30 days (DELETE
// /api/threads/:id), then purged. The list, Restore and Delete Now.

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// TrashedThread is one entry of GET /api/trash/threads.
type TrashedThread struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	DeletedAt    time.Time `json:"deletedAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
	MessageCount int       `json:"messageCount"`
}

// DaysLeft is how many days the thread stays in Recently Deleted, counting
// a part of a day as one, as "N days left" says it: 0 once it is due.
func (t TrashedThread) DaysLeft(now time.Time) int {
	left := t.ExpiresAt.Sub(now)
	if t.ExpiresAt.IsZero() || left <= 0 {
		return 0
	}
	return int((left + 24*time.Hour - 1) / (24 * time.Hour))
}

// TrashedThreads lists Recently Deleted, newest deleted first.
func (c *Client) TrashedThreads(ctx context.Context) ([]TrashedThread, error) {
	var out struct {
		Threads []TrashedThread `json:"threads"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/trash/threads", nil, &out); err != nil {
		return nil, err
	}
	return out.Threads, nil
}

// RestoreThread brings a thread back from Recently Deleted (404: not
// there; 409: a thread with its id exists).
func (c *Client) RestoreThread(ctx context.Context, id string) (*Thread, error) {
	var out struct {
		Thread Thread `json:"thread"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/trash/threads/"+url.PathEscape(id)+"/restore", map[string]any{}, &out); err != nil {
		return nil, err
	}
	return &out.Thread, nil
}

// PurgeTrashedThread deletes a thread in Recently Deleted for good.
func (c *Client) PurgeTrashedThread(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/trash/threads/"+url.PathEscape(id), nil, nil)
}
