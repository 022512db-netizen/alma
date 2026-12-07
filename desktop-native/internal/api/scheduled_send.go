package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// A thread's scheduled send (electron/scheduledSend.ts): a message the
// server sends by itself at a time, "继续" once a usage limit resets. It
// lives in the thread's metadata.scheduledSend, which every client reads;
// these set and cancel it.

// ScheduledSend is metadata.scheduledSend.
type ScheduledSend struct {
	Text      string `json:"text"`
	At        int64  `json:"at"` // ms epoch
	CreatedAt int64  `json:"createdAt"`
}

// Time is when it goes out.
func (s *ScheduledSend) Time() time.Time { return time.UnixMilli(s.At) }

// ThreadScheduledSend reads t's scheduled send; nil when there is none.
func ThreadScheduledSend(t *Thread) *ScheduledSend {
	if t == nil || len(t.Metadata) == 0 {
		return nil
	}
	var m struct {
		S *struct {
			Text      string   `json:"text"`
			At        *float64 `json:"at"`
			CreatedAt float64  `json:"createdAt"`
		} `json:"scheduledSend"`
	}
	if json.Unmarshal(t.Metadata, &m) != nil || m.S == nil || m.S.At == nil || m.S.Text == "" {
		return nil
	}
	return &ScheduledSend{Text: m.S.Text, At: int64(*m.S.At), CreatedAt: int64(m.S.CreatedAt)}
}

// SetScheduledSend is PUT /api/threads/:id/scheduled-send: text goes out at
// at (a time already past sends now).
func (c *Client) SetScheduledSend(ctx context.Context, threadID, text string, at time.Time, model string) (*ScheduledSend, error) {
	body := map[string]any{"text": text, "at": at.UnixMilli()}
	if model != "" {
		body["model"] = model
	}
	var out struct {
		ScheduledSend *ScheduledSend `json:"scheduledSend"`
	}
	if err := c.do(ctx, http.MethodPut, "/api/threads/"+url.PathEscape(threadID)+"/scheduled-send", body, &out); err != nil {
		return nil, err
	}
	return out.ScheduledSend, nil
}

// CancelScheduledSend is DELETE /api/threads/:id/scheduled-send.
func (c *Client) CancelScheduledSend(ctx context.Context, threadID string) error {
	return c.do(ctx, http.MethodDelete, "/api/threads/"+url.PathEscape(threadID)+"/scheduled-send", nil, nil)
}
