package turns

import (
	"context"
	"database/sql"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// webSearchProxy is Settings → Web Search → Advanced → Proxy (Discord:
// xinmm): a proxy URL that Alma's own search and fetch (Google in the app's
// web view, the HTTP search engines, the pages WebSearch and WebFetch read)
// go through in place of Settings → Network's proxy; "" when it is unset or
// names no proxy, and everything goes as before.
func webSearchProxy(ctx context.Context, dbf func() *sql.DB) string {
	ws := webSearchSettings(ctx, dbf)
	if ws == nil {
		return ""
	}
	raw, _ := ws.Val("proxy").(string)
	if _, ok := providers.ParseProxy(raw); !ok {
		return ""
	}
	return raw
}

// webScrapeProxy is the proxy as the app's "scrape" op takes it (desktop
// br_iab_scrape.go): {scheme, host, port, username, password}; nil for none.
func webScrapeProxy(raw string) *jsonx.Object {
	p, ok := providers.ParseProxy(raw)
	if !ok {
		return nil
	}
	o := jsonx.NewObject()
	o.Set("scheme", p.Scheme())
	o.Set("host", p.Host())
	o.Set("port", float64(p.Port()))
	if p.Username() != "" {
		o.Set("username", p.Username())
		o.Set("password", p.Password())
	}
	return o
}
