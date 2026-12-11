package nodebridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ErrDiscordGone is Node's 410 from /__alma_go/discord-rt: no
// GoShardingStrategy has that id any more (Node restarted, or the client
// was destroyed).
var ErrDiscordGone = errors.New("nodebridge: discord strategy gone")

// DiscordRT hands Node one ordered batch of gateway shard events (B20,
// /__alma_go/discord-rt): {op:'events', id, events}.
func (c *Client) DiscordRT(ctx context.Context, body []byte) error {
	addr := c.addrFor(ctx)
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

// discordBridgeHTTP carries the Go Discord brain's calls into its bot (op
// 'bridge'): the turn's context, TTS and media can take minutes, longer than
// the client's 10 s; the caller's context bounds each call.
var discordBridgeHTTP = &http.Client{Timeout: 15 * time.Minute, Transport: &http.Transport{Proxy: nil, IdleConnTimeout: 4 * time.Second}}

// DiscordBridge is one call of the Go Discord brain into its bot in Node
// (/__alma_go/discord-rt op 'bridge', internal/discordbridge).
func (c *Client) DiscordBridge(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	addr := c.addrFor(ctx)
	if addr == "" {
		return nil, fmt.Errorf("nodebridge: Node server is not running")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/__alma_go/discord-rt", bytes.NewReader(jsonx.Marshal(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(SecretHeader, c.Secret)
	resp, err := discordBridgeHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusGone {
		return nil, ErrDiscordGone
	}
	if resp.StatusCode != http.StatusOK {
		if len(data) > 4096 {
			data = data[:4096]
		}
		return nil, fmt.Errorf("nodebridge: discord-rt: HTTP %d %s", resp.StatusCode, data)
	}
	v, err := jsonx.Parse(data)
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("nodebridge: discord-rt: bad answer")
	}
	return o, nil
}
