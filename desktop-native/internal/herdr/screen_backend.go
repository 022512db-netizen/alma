package herdr

// Where a herdr host's API lives, as the screen, the remote screen and the
// simulator reach it: this computer's herdr behind the local server's
// /api/herdr routes, a remembered computer behind the tunnel at
// /api/herdr-remote/<token>/<host>/… on the same server. A minimal port of
// origin src/lib/herdr/backend.ts (the RPC, websocket and pane helpers the
// screen needs, on H1's Backend from store.go).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// wsClient is the HTTP client a websocket handshake uses: the backend's,
// minus its request timeout (the socket outlives it).
func (b *Backend) wsClient() *http.Client {
	if b.HTTP == nil {
		return http.DefaultClient
	}
	c := *b.HTTP
	c.Timeout = 0
	return &c
}

// callJSON sends body as JSON (nil for none) and returns the status and the
// decoded answer (nil when the body is not JSON: an older Alma answers
// unknown routes with its web app).
func (b *Backend) callJSON(ctx context.Context, method, path string, body any) (int, any, error) {
	var (
		r   Response
		err error
	)
	if body != nil {
		r, err = b.JSONRequest(ctx, method, path, body)
	} else {
		r, err = b.Request(ctx, method, path, nil, nil)
	}
	if err != nil {
		return 0, nil, err
	}
	return r.Status, r.JSON, nil
}

// RPC calls a herdr method through /api/herdr/rpc and returns its result.
func (b *Backend) RPC(ctx context.Context, method string, params map[string]any) (map[string]any, error) {
	if params == nil {
		params = map[string]any{}
	}
	status, v, err := b.callJSON(ctx, http.MethodPost, "/api/herdr/rpc", map[string]any{"method": method, "params": params})
	if err != nil {
		return nil, err
	}
	m, _ := v.(map[string]any)
	if e, ok := m["error"]; ok && e != nil {
		if em, ok := e.(map[string]any); ok {
			if s, ok := em["message"].(string); ok {
				return nil, errors.New(s)
			}
		}
		if s, ok := e.(string); ok {
			return nil, errors.New(s)
		}
		return nil, fmt.Errorf("herdr %s failed", method)
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("herdr %s: HTTP %d", method, status)
	}
	r, _ := m["result"].(map[string]any)
	return r, nil
}

// Dial opens a websocket on the host.
func (b *Backend) Dial(ctx context.Context, path string) (*websocket.Conn, error) {
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(dctx, b.WSURL(path), &websocket.DialOptions{HTTPClient: b.wsClient()})
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(64 << 20)
	return c, nil
}

// Escape is encodeURIComponent.
func Escape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// SendKeys sends named keys to a pane.
func (b *Backend) SendKeys(ctx context.Context, paneID string, keys []string) error {
	_, err := b.RPC(ctx, "pane.send_keys", map[string]any{"pane_id": paneID, "keys": keys})
	return err
}

// SendText types text into a pane.
func (b *Backend) SendText(ctx context.Context, paneID, text string) error {
	_, err := b.RPC(ctx, "pane.send_text", map[string]any{"pane_id": paneID, "text": text})
	return err
}

// ReadPane is pane.read's text: source "visible" or "recent", format
// "ansi" or "text", lines (0: herdr's default).
func (b *Backend) ReadPane(ctx context.Context, paneID, source, format string, lines int) (string, bool, error) {
	params := map[string]any{"pane_id": paneID, "source": source, "format": format}
	if lines > 0 {
		params["lines"] = lines
	}
	r, err := b.RPC(ctx, "pane.read", params)
	if err != nil {
		return "", false, err
	}
	rd, _ := r["read"].(map[string]any)
	s, ok := rd["text"].(string)
	return s, ok, nil
}

// PaneSize is the pane's size in cells, from pane.layout.
func (b *Backend) PaneSize(ctx context.Context, paneID string) (cols, rows int, ok bool) {
	r, err := b.RPC(ctx, "pane.layout", map[string]any{"pane_id": paneID})
	if err != nil {
		return 0, 0, false
	}
	lay, _ := r["layout"].(map[string]any)
	panes, _ := lay["panes"].([]any)
	for _, p := range panes {
		pm, _ := p.(map[string]any)
		if id, _ := pm["pane_id"].(string); id != paneID {
			continue
		}
		rect, _ := pm["rect"].(map[string]any)
		w, wok := rect["width"].(float64)
		h, hok := rect["height"].(float64)
		if wok && hok {
			return int(w), int(h), true
		}
	}
	return 0, 0, false
}

// OpenURL opens url on b's computer (POST /api/herdr/open-url): in a tab
// of its Chrome when the Chrome Relay is connected there (ChromeTab, shown
// here as the Remote Browser), else in its default browser, with the window
// it showed in (nil when that computer can't say: not a Mac, no screen
// helper). An Alma too old to know the route answers ErrOpenURLUnsupported.
func (b *Backend) OpenURL(ctx context.Context, link string) (OpenURLResult, error) {
	var r OpenURLResult
	status, v, err := b.callJSON(ctx, http.MethodPost, "/api/herdr/open-url", map[string]any{"url": link, "chrome": true})
	if err != nil {
		return r, err
	}
	m, _ := v.(map[string]any)
	if m == nil || status == http.StatusNotFound {
		return r, ErrOpenURLUnsupported
	}
	if status >= 400 {
		msg := fmt.Sprintf("open-url: HTTP %d", status)
		if e, ok := m["error"].(map[string]any); ok {
			if s, ok := e["message"].(string); ok && s != "" {
				msg = s
			}
		}
		return r, errors.New(msg)
	}
	if c, ok := m["chrome"].(map[string]any); ok {
		if id := int(num(c["tabId"])); id > 0 {
			r.ChromeTab = id
			return r, nil
		}
	}
	w, ok := m["window"].(map[string]any)
	if !ok {
		return r, nil
	}
	win := &ScreenWindow{ID: int(num(w["id"]))}
	win.App, _ = w["app"].(string)
	win.Title, _ = w["title"].(string)
	if win.ID > 0 {
		r.Window = win
	}
	return r, nil
}

// ErrOpenURLUnsupported: the other computer's Alma predates opening links there.
var ErrOpenURLUnsupported = errors.New("this computer's Alma can't open links yet")
