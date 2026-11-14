// Package browserrelay is the Go side of GET /api/browser-relay/config
// (electron/server.ts): the Chrome extension's bootstrap, which answers the
// relay's port and token.
//
// A request whose Origin is set and is not a chrome-extension:// origin
// gets 403 forbidden. The token belongs to whoever owns the relay socket:
// with the chrome-relay group on (B37) that is the Go server, which then
// answers the port and token too; otherwise those requests defer to
// chromeRelayManager in Node.
package browserrelay

import (
	"net/http"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the kill-switch name.
const Group = "browser-relay"

// Register adds the group's Go routes. answer serves an allowed request
// (the chrome-relay hub's port and token); nil defers it to Node.
func Register(r *router.Registry, answer func(http.ResponseWriter, *http.Request)) {
	r.Handle(http.MethodGet, "/api/browser-relay/config", Group, true, func(w http.ResponseWriter, req *http.Request, body []byte, over bool) error {
		return config(w, req, body, over, answer)
	})
}

func config(w http.ResponseWriter, r *http.Request, body []byte, over bool, answer func(http.ResponseWriter, *http.Request)) error {
	if len(body) > 0 || over {
		if _, ok := httpx.JSONBody(r, body, over); !ok {
			return httpx.ErrDefer // the body middleware's own answer
		}
	}
	// req.headers.origin: Node joins repeated Origin headers with ", ".
	origin := strings.Join(r.Header.Values("Origin"), ", ")
	if origin != "" && !strings.HasPrefix(origin, "chrome-extension://") {
		httpx.Error(w, r, http.StatusForbidden, "forbidden")
		return nil
	}
	if answer == nil {
		return httpx.ErrDefer
	}
	answer(w, r)
	return nil
}
