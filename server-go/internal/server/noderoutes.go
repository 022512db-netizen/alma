package server

// G23: the requests no Node route takes, answered while the lazy Node child
// is idle. With no plugin enabled (lazyBootNeed starts Node at boot for an
// enabled one) Node's route table is static: noderoutes.json, every HTTP
// route and path-scoped mount Node registers before its /api catch-all
// (electron/route-table.ts records them under ALMA_NODE_ROUTE_TABLE; the
// contract test TestCtNodeRouteTable keeps the file in step, with the rows
// of contract/ROUTES.md, which also lists the routes a platform or a
// setting leaves out) and the WebSocket paths of its connection handler.
//
//   - an /api request no Node route matches is the catch-all's
//     404 {"error":"Route not found","path":originalUrl};
//   - a /ws socket on a path no handler takes is accepted and never written
//     to.
//
// Only plain requests are answered: no body (express.json could answer
// 400 first), a pathname of plain characters (no percent-encoding or dot
// segments to decode as Express or WHATWG URL would), and a method Node
// routes (OPTIONS is cors()'s 204). A path that matches a row in any
// method, or a row Go cannot read, is Node's.
// Kill switch ALMA_NODE_GEN_LAZY_UNKNOWNROUTE=1.

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

//go:embed noderoutes.json
var nodeRoutesJSON []byte

// NodeRouteRow is one row of noderoutes.json.
type NodeRouteRow struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Regexp bool   `json:"regexp,omitempty"`
	Flags  string `json:"flags,omitempty"` // a RegExp's flags
}

// NodeRouteRows is the embedded table (TestCtNodeRouteTable reads it).
func NodeRouteRows() []NodeRouteRow {
	var rows []NodeRouteRow
	if json.Unmarshal(nodeRoutesJSON, &rows) != nil {
		return nil
	}
	return rows
}

type nodeRouteMatcher struct {
	ok     bool // false: the table did not load, or holds a row Go cannot read
	http   []func(segs []string, path string) bool
	wsPath map[string]bool
	wsPre  []string
}

var nodeRoutes = sync.OnceValue(func() *nodeRouteMatcher { return buildNodeRoutes(NodeRouteRows()) })

func buildNodeRoutes(rows []NodeRouteRow) *nodeRouteMatcher {
	m := &nodeRouteMatcher{ok: len(rows) > 0, wsPath: map[string]bool{}}
	for _, row := range rows {
		switch {
		case row.Method == "WS":
			if p, ok := strings.CutSuffix(row.Path, "/:rest"); ok {
				m.wsPre = append(m.wsPre, p+"/") // path.startsWith(p + '/')
			} else {
				m.wsPath[row.Path] = true
			}
		case row.Regexp:
			src, flags := row.Path, row.Flags
			if strings.Trim(flags, "i") != "" {
				m.ok = false // a flag RE2 does not take as JS does
				continue
			}
			if strings.Contains(flags, "i") {
				src = "(?i)" + src
			}
			re, err := regexp.Compile(src)
			if err != nil {
				m.ok = false
				continue
			}
			m.http = append(m.http, func(_ []string, path string) bool { return re.MatchString(path) })
		default:
			m.http = append(m.http, patternMatcher(row.Path, row.Method == "USE"))
		}
	}
	return m
}

// patternMatcher is a path-to-regexp pattern read loosely, so that it
// matches at least every path Express's would: a :param segment (or one
// holding a parameter) takes any segment, a segment with a wildcard or an
// optional group takes the rest, literals compare case-insensitively
// (Express routes are not case-sensitive), and a mount (USE) takes the
// paths below it too.
func patternMatcher(pattern string, mount bool) func(segs []string, path string) bool {
	pat := splitPath(pattern)
	return func(segs []string, _ string) bool {
		for i, p := range pat {
			if strings.ContainsAny(p, "{*(") {
				return true
			}
			if i >= len(segs) {
				return false
			}
			if strings.Contains(p, ":") {
				continue
			}
			if !strings.EqualFold(p, segs[i]) {
				return false
			}
		}
		return mount || len(segs) == len(pat)
	}
}

// splitPath is a path's segments with a trailing slash dropped (Express
// routes are not strict).
func splitPath(p string) []string {
	p = strings.TrimSuffix(strings.TrimPrefix(p, "/"), "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// rawPathname is the request target's path, undecoded and unnormalised.
func rawPathname(uri string) string {
	if i := strings.IndexAny(uri, "?#"); i >= 0 {
		uri = uri[:i]
	}
	return uri
}

// plainPath: a pathname with nothing to decode or normalise.
func plainPath(p string) bool {
	if strings.Contains(p, "//") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." {
			return false
		}
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("/-_.~", c) >= 0) {
			return false
		}
	}
	return true
}

func (s *Server) unknownRoutesIdle(ctx context.Context) bool {
	return s.idleFor("UNKNOWNROUTE") && s.pluginsIdle(ctx) && nodeRoutes().ok
}

// nodeUnknownRoute answers the catch-all's 404 for an /api request no Node
// route takes, while Node is idle. false: the request is Node's.
func (s *Server) nodeUnknownRoute(w http.ResponseWriter, r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
	default:
		return false
	}
	if r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		return false
	}
	p := rawPathname(r.RequestURI)
	if !strings.HasPrefix(p, "/api/") || len(p) == len("/api/") || !plainPath(p) {
		return false
	}
	if !s.unknownRoutesIdle(r.Context()) {
		return false
	}
	m := nodeRoutes()
	segs := splitPath(p)
	for _, match := range m.http {
		if match(segs, p) {
			return false
		}
	}
	if s.revoked(r.Context(), r.Header) {
		if isPhoneRequest(r.Header) {
			s.Bridge.PhoneSeen()
		}
		httpx.Error(w, r, http.StatusForbidden, "device_revoked")
		return true
	}
	if isPhoneRequest(r.Header) {
		s.Bridge.PhoneSeen()
	}
	o := jsonx.NewObject()
	o.Set("error", "Route not found")
	o.Set("path", r.RequestURI) // req.originalUrl
	httpx.JSON(w, r, http.StatusNotFound, o)
	return true
}

// nodeUnknownSocket accepts a /ws socket no Node handler takes and holds it
// open without a word, as Node's connection handler does, while Node is
// idle. false: the socket is Node's.
func (s *Server) nodeUnknownSocket(w http.ResponseWriter, r *http.Request) bool {
	p := rawPathname(r.RequestURI)
	if !strings.HasPrefix(p, "/ws/") || !plainPath(p) {
		return false
	}
	if !s.unknownRoutesIdle(r.Context()) {
		return false
	}
	m := nodeRoutes()
	if m.wsPath[p] {
		return false
	}
	for _, pre := range m.wsPre {
		if strings.HasPrefix(p, pre) {
			return false
		}
	}
	if s.revoked(r.Context(), r.Header) {
		return false // Node's close 4403
	}
	if isPhoneRequest(r.Header) {
		s.Bridge.PhoneSeen()
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // like the ws package: any Origin
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return true
	}
	conn.SetReadLimit(100 << 20) // ws's default maxPayload
	for {
		if _, _, err := conn.Read(context.Background()); err != nil {
			_ = conn.CloseNow()
			return true
		}
	}
}
