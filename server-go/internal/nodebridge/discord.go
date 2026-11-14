package nodebridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// ErrDiscordGone is Node's 410 from /__alma_go/discord-rt: no
// GoShardingStrategy has that id any more (Node restarted, or the client
// was destroyed).
var ErrDiscordGone = errors.New("nodebridge: discord strategy gone")

// DiscordRT hands Node one ordered batch of gateway shard events (B20,
// /__alma_go/discord-rt): {op:'events', id, events}.
func (c *Client) DiscordRT(ctx context.Context, body []byte) error {
	addr := c.Addr()
	if addr == "" {
		return fmt.Errorf("nodebridge: Node server is not running")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/__alma_go/discord-rt", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(SecretHeader, c.Secret)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusGone:
		return ErrDiscordGone
	}
	return fmt.Errorf("nodebridge: discord-rt: HTTP %d %s", resp.StatusCode, data)
}
