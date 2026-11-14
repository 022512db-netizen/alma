package nodebridge

import (
	"context"
	"errors"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The Chrome Relay's calls into Node (POST /__alma_go/chrome-relay,
// electron/go-b37-bridge.ts, B37).

// ChromeRelayState is op 'state': the connection state Node's
// chromeRelayManager mirrors for its tools ({seq, connected, attachedTabs}).
func (c *Client) ChromeRelayState(ctx context.Context, state *jsonx.Object) error {
	body := state.Clone()
	body.Set("op", "state")
	return c.post(ctx, "/__alma_go/chrome-relay", body)
}

// ChromeRelayExtensionSource is op 'extension-source': the bundled
// extension folder (getBundledExtensionPath, which reads Electron's paths).
func (c *Client) ChromeRelayExtensionSource(ctx context.Context) (string, error) {
	body := jsonx.NewObject()
	body.Set("op", "extension-source")
	v, err := c.call(ctx, "/__alma_go/chrome-relay", body)
	if err != nil {
		return "", err
	}
	p, ok := jsonx.AsObject(v)
	if !ok {
		return "", fmt.Errorf("nodebridge: chrome-relay extension-source: bad answer")
	}
	s, ok := p.Val("path").(string)
	if !ok {
		return "", fmt.Errorf("nodebridge: chrome-relay extension-source: bad answer")
	}
	return s, nil
}

// ChromeRelayMarkdown is op 'html-to-markdown': chromeRelayManager's
// htmlToMarkdown (Turndown with the gfm plugin) for read (B71). A throw
// comes back as its message.
func (c *Client) ChromeRelayMarkdown(ctx context.Context, html any) (string, error) {
	body := jsonx.NewObject()
	body.Set("op", "html-to-markdown")
	body.Set("html", html)
	v, err := c.call(ctx, "/__alma_go/chrome-relay", body)
	if err != nil {
		return "", err
	}
	p, ok := jsonx.AsObject(v)
	if !ok {
		return "", fmt.Errorf("nodebridge: chrome-relay html-to-markdown: bad answer")
	}
	if e, ok := p.Val("error").(string); ok {
		return "", errors.New(e)
	}
	s, ok := p.Val("markdown").(string)
	if !ok {
		return "", fmt.Errorf("nodebridge: chrome-relay html-to-markdown: bad answer")
	}
	return s, nil
}

// ChromeRelayReadability is op 'readability-source': the
// @mozilla/readability Readability.js source read injects (B71).
func (c *Client) ChromeRelayReadability(ctx context.Context) (string, error) {
	body := jsonx.NewObject()
	body.Set("op", "readability-source")
	v, err := c.call(ctx, "/__alma_go/chrome-relay", body)
	if err != nil {
		return "", err
	}
	p, ok := jsonx.AsObject(v)
	if !ok {
		return "", fmt.Errorf("nodebridge: chrome-relay readability-source: bad answer")
	}
	s, ok := p.Val("source").(string)
	if !ok {
		return "", fmt.Errorf("nodebridge: chrome-relay readability-source: bad answer")
	}
	return s, nil
}
