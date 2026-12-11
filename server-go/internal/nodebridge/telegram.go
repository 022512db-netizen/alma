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

// ErrTelegramGone is Node's 410 from /__alma_go/telegram-rt: no bot has
// that id any more (Node restarted, or the bot stopped).
var ErrTelegramGone = errors.New("nodebridge: telegram bot gone")

// TelegramRT is one call of the Go Telegram runtime into Node (B19,
// /__alma_go/telegram-rt): op updates | defer.
func (c *Client) TelegramRT(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	return c.telegramRT(ctx, c.HTTP, 1<<20, body)
}

// telegramBridgeHTTP carries the Go Telegram brain's calls into its bot
// (op 'bridge'): transcription, TTS and the turn's context can take minutes,
// longer than the client's 10 s; the caller's context bounds each call.
var telegramBridgeHTTP = &http.Client{Timeout: 15 * time.Minute, Transport: &http.Transport{Proxy: nil, IdleConnTimeout: 4 * time.Second}}

// TelegramBridge is one call of the Go Telegram brain into its bot in Node
// (/__alma_go/telegram-rt op 'bridge', internal/telegrambridge).
func (c *Client) TelegramBridge(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	return c.telegramRT(ctx, telegramBridgeHTTP, 64<<20, body)
}

func (c *Client) telegramRT(ctx context.Context, hc *http.Client, limit int64, body *jsonx.Object) (*jsonx.Object, error) {
	addr := c.addrFor(ctx)
	if addr == "" {
		return nil, fmt.Errorf("nodebridge: Node server is not running")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/__alma_go/telegram-rt", bytes.NewReader(jsonx.Marshal(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(SecretHeader, c.Secret)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusGone {
		return nil, ErrTelegramGone
	}
	if resp.StatusCode != http.StatusOK {
		if len(data) > 4096 {
			data = data[:4096]
		}
		return nil, fmt.Errorf("nodebridge: telegram-rt: HTTP %d %s", resp.StatusCode, data)
	}
	v, err := jsonx.Parse(data)
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("nodebridge: telegram-rt: bad answer")
	}
	return o, nil
}
