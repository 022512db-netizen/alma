package server

import (
	"context"
	"errors"
	"os"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/iabfetch"
	"github.com/yetone/alma/server-go/internal/iabhost"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/jsurl"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/toolcookies"
)

// registerIabFetch is G203: POST /api/iab/fetch (`alma iab fetch`) and
// POST /api/iab/clipboard in Go. ALMA_NODE_IAB_FETCH=1 leaves both to Node.
func (s *Server) registerIabFetch(r *router.Registry, jar *toolcookies.Service) {
	if os.Getenv("ALMA_NODE_IAB_FETCH") == "1" || s.Iab == nil {
		return
	}
	deps := iabfetch.HTTPDeps{Fetch: s.iabNetFetch, CookieFor: iabCookieFor(jar)}
	rt := &iabfetch.Routes{
		Host:     s.Iab,
		Settings: s.Settings.Stored,
		HTTP: func(ctx context.Context, url string, o iabfetch.Options) (*jsonx.Object, error) {
			return iabfetch.OverHTTP(ctx, url, o, deps)
		},
	}
	rt.Register(r, iabhost.Group)
}

// iabNetFetch is networkFetch(url, {headers, redirect: 'follow', signal}).
func (s *Server) iabNetFetch(ctx context.Context, url string, headers []iabfetch.Header) (*iabfetch.Response, error) {
	hs := make([]providers.Header, len(headers))
	for i, h := range headers {
		hs[i] = providers.Header{Name: h.Name, Value: h.Value}
	}
	res, err := providers.NetForward(ctx, s.DB, "GET", url, hs, nil)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// "fetch failed" gets its cause appended in iabFetch.ts: Node's.
		if providers.IsFetchError(err) && err.Error() != "fetch failed" {
			return nil, &iabfetch.FetchError{Msg: err.Error()}
		}
		return nil, httpx.ErrDefer
	}
	return &iabfetch.Response{Status: res.Status, Header: res.Header, Body: res.Body, FinalURL: res.FinalURL}, nil
}

// iabCookieFor is toolCookieJar.headerFor(url).
func iabCookieFor(jar *toolcookies.Service) func(string) (string, error) {
	return func(raw string) (string, error) {
		if jar == nil {
			return "", httpx.ErrDefer
		}
		u, ok, sure := jsurl.Parse(raw)
		if !sure {
			return "", httpx.ErrDefer
		}
		if !ok {
			return "", nil
		}
		c, err := jar.HeaderFor(u.Protocol, u.Hostname, u.Pathname)
		if errors.Is(err, toolcookies.ErrDefer) {
			return "", httpx.ErrDefer
		}
		return c, err
	}
}
