package server

// G401: a herdr route that defers, while Go runs herdr, is answered here.
// With herdr on Go (G136) the Node child starts with ALMA_GO_HERDR=1 and
// registerHerdrRoutes (electron/herdr/index.ts) returns before mounting a
// single route, so a Go herdr handler that deferred woke Node for nothing
// but its catch-all 404 {"error":"Route not found","path":originalUrl}:
// the phones' Files sheet, landed list, chat turns, images and recaps each
// waited for a Node boot to learn that (native.log: "Node also needed:
// proxy GET /api/herdr/files", then "Unmatched route"). Go answers that
// 404 itself.
//
// Only paths no other Node route takes: herdr's computers
// (electron/herdr/computers.ts) and the swarms (electron/swarm/routes.ts)
// are mounted outside registerHerdrRoutes, and stay Node's, as does any
// path a row of noderoutes.json outside /api/herdr/ matches. A request
// with a body is answered only where Node's express.json would have let it
// through to the catch-all: a JSON object or array, plainly encoded.
// Anything else goes to Node as before.

import (
	"bytes"
	"encoding/json"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// herdrNodeElsewhere is the /api/herdr/ routes Node mounts outside
// registerHerdrRoutes.
func herdrNodeElsewhere(p string) bool {
	return p == "/api/herdr/computers" || p == "/api/herdr/swarms" || p == "/api/herdr/swarm" || strings.HasPrefix(p, "/api/herdr/swarm/")
}

// herdrOtherRoutes matches the Node routes a herdr path could still reach
// with herdr on Go; ok is false when a row cannot be read.
var herdrOtherRoutes = sync.OnceValues(func() ([]func(segs []string, path string) bool, bool) {
	var out []func(segs []string, path string) bool
	rows := NodeRouteRows()
	if len(rows) == 0 {
		return nil, false
	}
	for _, row := range rows {
		switch {
		case row.Method == "WS":
		case row.Regexp:
			src, flags := row.Path, row.Flags
			if strings.Trim(flags, "i") != "" {
				return nil, false
			}
			if strings.Contains(flags, "i") {
				src = "(?i)" + src
			}
			re, err := regexp.Compile(src)
			if err != nil {
				return nil, false
			}
			out = append(out, func(_ []string, path string) bool { return re.MatchString(path) })
		case strings.HasPrefix(row.Path, "/api/herdr/") && !herdrNodeElsewhere(row.Path):
			// registerHerdrRoutes', not mounted under ALMA_GO_HERDR=1
		default:
			out = append(out, patternMatcher(row.Path, row.Method == "USE"))
		}
	}
	return out, true
})

// herdrBodyPassesNode: Node's body parsers hand this body on to the
// catch-all (no body, or a JSON object or array express.json reads).
func herdrBodyPassesNode(r *http.Request, body []byte, over bool) bool {
	if r.ContentLength == 0 && len(r.TransferEncoding) == 0 {
		return true
	}
	if over || len(body) == 0 || r.Header.Get("Content-Encoding") != "" {
		return false
	}
	mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		return false
	}
	if cs, ok := params["charset"]; ok && !strings.EqualFold(cs, "utf-8") {
		return false
	}
	t := bytes.TrimLeft(body, " \t\n\r")
	return len(t) > 0 && (t[0] == '{' || t[0] == '[') && json.Valid(body)
}

// herdrDeferNotFound answers Node's catch-all 404 for a deferred herdr
// request while Go runs herdr. false: the request is Node's.
func (s *Server) herdrDeferNotFound(w http.ResponseWriter, r *http.Request, body []byte, over bool) bool {
	if s.herdrRT == nil {
		return false
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
	default:
		return false
	}
	p := rawPathname(r.RequestURI)
	if !strings.HasPrefix(p, "/api/herdr/") || !plainPath(p) || herdrNodeElsewhere(strings.TrimSuffix(p, "/")) {
		return false
	}
	others, ok := herdrOtherRoutes()
	if !ok || !herdrBodyPassesNode(r, body, over) {
		return false
	}
	segs := splitPath(p)
	for _, match := range others {
		if match(segs, p) {
			return false
		}
	}
	o := jsonx.NewObject()
	o.Set("error", "Route not found")
	o.Set("path", r.RequestURI) // req.originalUrl
	httpx.JSON(w, r, http.StatusNotFound, o)
	return true
}
