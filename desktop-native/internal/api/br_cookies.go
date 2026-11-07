package api

import (
	"context"
	"net/url"
)

// The headless tool cookie jar (server-patches/tool-cookies.patch,
// electron/toolCookieJar.ts): what Electron keeps in the persist:alma-browser
// partition for WebFetch/WebSearch, and what main.ts's
// xiaohongshu-*-cookies handlers read and write.

// BrToolCookie is a cookie in the cookie-editor.com shape main.ts exports.
type BrToolCookie struct {
	Domain         string  `json:"domain"`
	ExpirationDate float64 `json:"expirationDate,omitempty"`
	HostOnly       bool    `json:"hostOnly"`
	HTTPOnly       bool    `json:"httpOnly"`
	Name           string  `json:"name"`
	Path           string  `json:"path"`
	SameSite       string  `json:"sameSite,omitempty"`
	Secure         bool    `json:"secure"`
	Session        bool    `json:"session"`
	StoreID        string  `json:"storeId,omitempty"`
	Value          string  `json:"value"`
}

func brToolCookiesPath(domain string) string {
	p := "/api/tool-cookies"
	if domain != "" {
		p += "?domain=" + url.QueryEscape(domain)
	}
	return p
}

// BrToolCookies is GET /api/tool-cookies[?domain=]: the domain's cookies
// and its subdomains'. A server without the patch fails (404, or the
// renderer's HTML that does not decode).
func (c *Client) BrToolCookies(ctx context.Context, domain string) ([]BrToolCookie, error) {
	var out struct {
		Success bool           `json:"success"`
		Cookies []BrToolCookie `json:"cookies"`
	}
	if err := c.do(ctx, "GET", brToolCookiesPath(domain), nil, &out); err != nil {
		return nil, err
	}
	if !out.Success {
		return nil, &Error{Status: 500, Message: "tool cookies: no success"}
	}
	return out.Cookies, nil
}

// BrSetToolCookies is POST /api/tool-cookies: upserts; returns the count
// kept (invalid ones are skipped, as main.ts's import does).
func (c *Client) BrSetToolCookies(ctx context.Context, cookies []BrToolCookie) (int, error) {
	if cookies == nil {
		cookies = []BrToolCookie{}
	}
	var out struct {
		ImportedCount int `json:"importedCount"`
	}
	err := c.do(ctx, "POST", "/api/tool-cookies", map[string]any{"cookies": cookies}, &out)
	return out.ImportedCount, err
}

// BrClearToolCookies is DELETE /api/tool-cookies[?domain=].
func (c *Client) BrClearToolCookies(ctx context.Context, domain string) (int, error) {
	var out struct {
		ClearedCount int `json:"clearedCount"`
	}
	err := c.do(ctx, "DELETE", brToolCookiesPath(domain), nil, &out)
	return out.ClearedCount, err
}
