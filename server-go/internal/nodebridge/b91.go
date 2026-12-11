package nodebridge

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
)

// DiscordRoute posts one op of the /api/discord/* routes Go serves (B91)
// to Node's /__alma_go/discord-route (electron/go-b91-bridge.ts): the
// discord.js caches and the bot's bookkeeping only Node holds. body is
// already JSON; the answer is Node's JSON.
func (c *Client) DiscordRoute(ctx context.Context, body []byte) ([]byte, error) {
	addr := c.addrFor(ctx)
	if addr == "" {
		return nil, fmt.Errorf("nodebridge: Node server is not running")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/__alma_go/discord-route", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(SecretHeader, c.Secret)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("nodebridge: discord-route: HTTP %d %.200s", resp.StatusCode, data)
	}
	return data, nil
}
