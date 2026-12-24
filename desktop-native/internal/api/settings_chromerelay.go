package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
)

// ChromeRelayStatus is GET /api/chrome-relay/status.
type ChromeRelayStatus struct {
	Connected     bool    `json:"connected"`
	AttachedTabs  []int64 `json:"attachedTabs"`
	ExtensionPath string  `json:"extensionPath"`
	// n1: 3913611c
	ExtensionError string `json:"extensionError"`

	Version  string `json:"version"`
	Browser  string `json:"browser"`  // the one it is, or was last, in
	Outdated bool   `json:"outdated"` // connected, from before 2.0, and has to be reloaded once
	Seen     bool   `json:"seen"`     // not connected now, but it has been
}

// ChromeRelayStatus reports the extension connection, attached tabs and
// the unpacked extension's path.
func (c *Client) ChromeRelayStatus(ctx context.Context) (*ChromeRelayStatus, error) {
	var out ChromeRelayStatus
	if err := c.do(ctx, "GET", "/api/chrome-relay/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ChromeRelayToken is GET /api/chrome-relay/token.
func (c *Client) ChromeRelayToken(ctx context.Context) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	err := c.do(ctx, "GET", "/api/chrome-relay/token", nil, &out)
	return out.Token, err
}

// ChromeRelayRegenerateToken is POST /api/chrome-relay/token/regenerate.
func (c *Client) ChromeRelayRegenerateToken(ctx context.Context) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	err := c.do(ctx, "POST", "/api/chrome-relay/token/regenerate", nil, &out)
	return out.Token, err
}

// ChromeRelayLaunchError is a failed launch-chrome: the body's code
// (LOAD_EXTENSION_UNSUPPORTED, CHROME_NOT_FOUND, or empty).
type ChromeRelayLaunchError struct{ Code string }

func (e *ChromeRelayLaunchError) Error() string { return "launch chrome: " + e.Code }

// ChromeRelayLaunchChrome is POST /api/chrome-relay/launch-chrome. A
// non-2xx reply comes back as *ChromeRelayLaunchError; other errors
// (the server unreachable) as they are.
func (c *Client) ChromeRelayLaunchChrome(ctx context.Context) error {
	// do() keeps only the body's error message; the code is needed here.
	req, err := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/chrome-relay/launch-chrome", nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var body struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(data, &body)
		return &ChromeRelayLaunchError{Code: body.Code}
	}
	return nil
}
