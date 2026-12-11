package nodebridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ErrBrainGone is Node's 410 from a channel bot's /__alma_go/<bot>-rt: no
// bridge has that id any more (Node restarted, or the bot stopped).
var ErrBrainGone = errors.New("nodebridge: channel bot gone")

// FeishuBridge is one call of the Go Feishu brain into its bot in Node
// (/__alma_go/feishu-rt op 'bridge', internal/feishubridge).
func (c *Client) FeishuBridge(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	return c.brainBridge(ctx, "/__alma_go/feishu-rt", body)
}

// WeixinBridge is one call of the Go WeChat brain into its bot in Node
// (/__alma_go/weixin-rt op 'bridge', internal/weixinbridge).
func (c *Client) WeixinBridge(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	return c.brainBridge(ctx, "/__alma_go/weixin-rt", body)
}

// brainBridge posts one {op:'bridge', id, call, args} to a channel bot's
// runtime path and answers its {ok, result | error}. The calls can take
// minutes (sends, downloads), so they use the long client (the caller's
// context bounds each one).
func (c *Client) brainBridge(ctx context.Context, path string, body *jsonx.Object) (*jsonx.Object, error) {
	addr := c.addrFor(ctx)
	if addr == "" {
		return nil, fmt.Errorf("nodebridge: Node server is not running")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+path, bytes.NewReader(jsonx.Marshal(body)))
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
		return nil, ErrBrainGone
	}
	if resp.StatusCode != http.StatusOK {
		if len(data) > 4096 {
			data = data[:4096]
		}
		return nil, fmt.Errorf("nodebridge: %s: HTTP %d %s", path, resp.StatusCode, data)
	}
	v, err := jsonx.Parse(data)
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("nodebridge: %s: bad answer", path)
	}
	return o, nil
}
