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

// ErrTelegramGone is Node's 410 from /__alma_go/telegram-rt: no bot has
// that id any more (Node restarted, or the bot stopped).
var ErrTelegramGone = errors.New("nodebridge: telegram bot gone")

// TelegramRT is one call of the Go Telegram runtime into Node (B19,
// /__alma_go/telegram-rt): op updates | defer.
func (c *Client) TelegramRT(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	addr := c.Addr()
	if addr == "" {
		return nil, fmt.Errorf("nodebridge: Node server is not running")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/__alma_go/telegram-rt", bytes.NewReader(jsonx.Marshal(body)))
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
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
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
