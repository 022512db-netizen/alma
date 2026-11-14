package nodebridge

import (
	"context"
	"net/http"
	"time"
)

// cronHTTP carries cron ops; a delivery (Telegram, Discord) can take minutes.
var cronHTTP = &http.Client{Timeout: 15 * time.Minute, Transport: &http.Transport{Proxy: nil, IdleConnTimeout: 4 * time.Second}}

// Cron runs one op of the Go cron scheduler in Node (POST /__alma_go/cron):
// run observers, thread creation, a main-session prompt, a stored reply,
// deliveries and posts. long lifts the 10 s client timeout.
func (c *Client) Cron(ctx context.Context, body any, long bool) (any, error) {
	if long {
		return c.callWith(ctx, cronHTTP, "/__alma_go/cron", body)
	}
	return c.call(ctx, "/__alma_go/cron", body)
}

// Heartbeat runs one op of Node's HeartbeatService (POST
// /__alma_go/heartbeat): configure (reload config, prepare the socket) or
// tick (one heartbeat turn).
func (c *Client) Heartbeat(ctx context.Context, body any) (any, error) {
	return c.call(ctx, "/__alma_go/heartbeat", body)
}
