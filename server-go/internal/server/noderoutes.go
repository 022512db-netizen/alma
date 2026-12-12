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
//   - G463: any other path, when Node serves no web UI (ALMA_WEB_DIR with
//     an index.html, the headless server's), is finalhandler's 404 page
//     "Cannot GET /x" (a browser's /favicon.ico after the MCP sign-in page
//     woke Node).
//
// Only plain requests are answered: no body (express.json could answer
// 400 first), a pathname of plain characters (no percent-encoding or dot
// segments to decode as Express or WHATWG URL would), and a method Node
// routes (OPTIONS is cors()'s 204). A path a row of the request's method
// matches (G464: a GET row takes HEAD too, ALL and a mount every method;
// a mount that only calls next() takes none), or a row Go cannot read, is
// Node's.
// Kill switch ALMA_NODE_GEN_LAZY_UNKNOWNROUTE=1.

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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
	ok   bool // false: the table did not load, or holds a row Go cannot read
	http []func(segs []string, path string) bool
	// methods[i] is http[i]'s row method (G464): Express skips a route
	// whose method is not the request's.
	methods []string
	wsPath  map[string]bool
	wsPre   []string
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
			m.methods = append(m.methods, row.Method)
		case row.Method == "USE" && passThroughMounts[row.Path]:
		default:
			m.http = append(m.http, patternMatcher(row.Path, row.Method == "USE"))
			m.methods = append(m.methods, row.Method)
		}
	}
	return m
}

// passThroughMounts (G464) are app.use middlewares that never answer: they
// set up the request and call next(), so a path only they match falls to
// the catch-all. /api/workspaces/:id runs the rest on the workspace's host
// (runWithWorkspaceHost(..., () => next())).
var passThroughMounts = map[string]bool{"/api/workspaces/:id": true}

// rowTakesMethod (G464): a row of this method handles a request of that
// one. app.get also takes HEAD; app.all, app.use and the regexp rows (all
// ALL) take every method.
func rowTakesMethod(row, method string) bool {
	switch row {
	case "ALL", "USE":
		return true
	case http.MethodGet:
		return method == http.MethodGet || method == http.MethodHead
	}
	return row == method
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
	api := strings.HasPrefix(p, "/api/")
	if api && len(p) == len("/api/") || !strings.HasPrefix(p, "/") || !plainPath(p) {
		return false
	}
	// G463: a path Express's /api mount may take (it is not case-sensitive)
	// is the /api branch's or Node's.
	if !api && len(p) >= len("/api") && strings.EqualFold(p[:len("/api")], "/api") {
		return false
	}
	if !s.unknownRoutesIdle(r.Context()) || !api && s.nodeServesWeb() {
		return false
	}
	m := nodeRoutes()
	segs := splitPath(p)
	for i, match := range m.http {
		if rowTakesMethod(m.methods[i], r.Method) && match(segs, p) {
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
	if !api {
		cannotPage(w, r, p)
		return true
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

// nodeServesWeb: the Node child would serve the headless web UI, which
// takes every path the routes leave (server.ts: ALMA_WEB_DIR with an
// index.html). Not known: true.
func (s *Server) nodeServesWeb() bool {
	e, ok := s.nodeProcessEnv()
	if !ok {
		return true
	}
	dir := e.get("ALMA_WEB_DIR")
	if dir == "" {
		return false
	}
	if !filepath.IsAbs(dir) {
		return true // read from Node's working directory
	}
	_, err := os.Stat(filepath.Join(dir, "index.html"))
	return err == nil
}

// cannotPage is finalhandler's 404 for a request no route took: "Cannot
// <METHOD> <pathname>" in its HTML page, without an ETag (it writes the
// response itself). p is a plainPath, which encodeUrl and escapeHtml leave
// as it is.
func cannotPage(w http.ResponseWriter, r *http.Request, p string) {
	body := "<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<title>Error</title>\n</head>\n<body>\n<pre>Cannot " +
		r.Method + " " + p + "</pre>\n</body>\n</html>\n"
	h := w.Header()
	httpx.Common(h)
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusNotFound)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, body)
	}
}
