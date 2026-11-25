// Package refs is the Go port of part of the references route group
// (electron/references/api.ts): the pure database reads (outlinks,
// backlink-counts, recent, snippets list), the small writes whose Node
// follow-ups are a resolve-cache drop and a /ws/threads broadcast (snippet
// rename and delete, unlink, time-clue ignore, open), and the request
// validation of the routes that stay in Node, and (B21) the scratch tray:
// its routes, its stored copies and its clock (scratch.go). Node keeps the
// reference providers and the resolve cache; after a Go write the bridge
// (nodebridge.RefsEffect) drops the stale cache entries and broadcasts
// through Node's broadcastThreadSync.
//
// (B42) The time clues — the list, the calendar days and seen receipts —
// are read and written here too (timeclues.go).
//
// (B84) GET /api/refs/search is answered here when every requested kind's
// provider is (search.go, search_providers.go).
//
// Everything else (resolve, backlinks with their excerpts, graph,
// related, context, text/web scratch promotion, snippet creation, the
// time index, translate, reindex, date-calendar, link) is answered by Node:
// those handlers return httpx.ErrDefer once the request passes validation.
package refs

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

// Group is the route group's kill-switch name.
const Group = "refs"

// Service serves the refs group.
type Service struct {
	DB      func() *sql.DB // nil until the database is open
	Bridge  *nodebridge.Client
	DataDir string        // userData: the scratch tray's copies live in scratch-references/ (empty: the tray is Node's)
	CronDir func() string // jobs.json's directory for the time clues ("" or nil: those routes defer)

	HTTP   *http.Client                                         // storeCopy's fetch (nil: providers.GlobalClient)
	Now    func() time.Time                                     // tests
	Effect func(invalidate *string, typ string, data any) error // tests: replaces Bridge.RefsEffect

	// B84 search: each nil makes the kinds that need it defer.
	SearchRuntime func(ctx context.Context, want []string) (*jsonx.Object, error) // nodebridge.RefsSearchRuntime
	Agents        func(ctx context.Context) ([]*jsonx.Object, error)              // settings ManagedAgentProfiles
	Tasks         func(ctx context.Context) (string, error)                       // nodebridge.AgentTasks
	Rearview      func(ctx context.Context, limit float64) ([]*jsonx.Object, error)
	HasPlan       func(dir string) (found, ok bool) // plan.HasPlanRoot

	// G23: link, backlinks, context and resolve (thread, message and snippet) in Go while the lazy Node child is
	// idle (nil or false: Node's). Kill switch ALMA_NODE_GEN_LAZY_REFSLINK=1.
	LinksIdle func() bool
	Context   func(ctx context.Context, threadID string) (text string, found bool, err error) // turnrefs.ThreadContext
	Resolve   func(ctx context.Context, uri string, full bool) (*jsonx.Object, bool, error)   // turnrefs.Resolve

	scratchMu sync.Mutex // one scratch write at a time, as on Node's event loop
}

var errDefer = httpx.ErrDefer

// Register adds the group's routes in Express's order.
func (s *Service) Register(r *router.Registry) {
	h := func(m, p string, body bool, fn router.Handler) { r.Handle(m, p, Group, body, fn) }
	h(http.MethodGet, "/api/refs/scratch", false, s.listScratch)
	h(http.MethodPost, "/api/refs/scratch", true, s.createScratch)
	h(http.MethodDelete, "/api/refs/scratch/:id", false, s.deleteScratch)
	h(http.MethodPost, "/api/refs/scratch/:id/promote", true, s.promoteScratch)
	h(http.MethodGet, "/api/refs/time-clues", false, s.timeClues)
	h(http.MethodGet, "/api/refs/time-clues/days", false, s.timeClueDays)
	h(http.MethodPost, "/api/refs/time-clues/seen", true, s.timeCluesSeen)
	h(http.MethodPost, "/api/refs/time-clues/ignore", true, s.ignoreTimeClue)
	h(http.MethodGet, "/api/refs/date-calendar", false, s.dateCalendar) // B44
	h(http.MethodPost, "/api/refs/time-index", true, s.timeIndex)
	h(http.MethodGet, "/api/refs/kinds", false, s.kinds)    // B44
	h(http.MethodGet, "/api/refs/search", false, s.search)  // B84
	h(http.MethodGet, "/api/refs/resolve", true, s.resolve) // G23: thread, message, snippet
	h(http.MethodPost, "/api/refs/resolve", true, s.resolve)
	h(http.MethodGet, "/api/refs/backlinks", false, s.backlinks)
	h(http.MethodGet, "/api/refs/outlinks", false, s.outlinks)
	h(http.MethodGet, "/api/refs/graph", false, requireQuery("uri", "uri is required"))
	h(http.MethodPost, "/api/refs/backlink-counts", true, s.backlinkCounts)
	h(http.MethodGet, "/api/refs/recent", false, s.recent)
	h(http.MethodGet, "/api/refs/snippets", false, s.listSnippets)
	h(http.MethodPost, "/api/refs/translate", true, s.translate)
	h(http.MethodPost, "/api/refs/snippets", true, s.requireBody("threadId and text are required", "threadId", "text"))
	h(http.MethodPost, "/api/refs/snippets/from-turns", true, s.fromTurns)
	h(http.MethodPatch, "/api/refs/snippets/:id", true, s.renameSnippet)
	h(http.MethodGet, "/api/refs/recipes", false, s.getRecipes)
	h(http.MethodPost, "/api/refs/recipes/state", true, s.recipeState)
	h(http.MethodDelete, "/api/refs/snippets/:id", false, s.deleteSnippet)
	h(http.MethodPost, "/api/refs/open", true, s.open)
	h(http.MethodGet, "/api/refs/related", false, requireQuery("uri", "uri is required"))
	h(http.MethodPost, "/api/refs/link", true, s.link)
	h(http.MethodPost, "/api/refs/unlink", true, s.unlink)
	h(http.MethodGet, "/api/refs/context", false, s.refContext)
	h(http.MethodPost, "/api/refs/reindex", true, s.reindex) // B44
}

// ---- request helpers -------------------------------------------------

// query is req.query under Express 5's "simple" parser (querystring). Inputs
// where Go's parser and querystring could disagree (bad escapes, ';',
// non-UTF-8, more than querystring's 1000 keys) are left to Node.
func query(r *http.Request) (url.Values, bool) {
	raw := r.URL.RawQuery
	if strings.Count(raw, "&") >= 999 {
		return nil, false
	}
	v, err := url.ParseQuery(raw)
	if err != nil {
		return nil, false
	}
	for k, vs := range v {
		if !utf8.ValidString(k) {
			return nil, false
		}
		for _, s := range vs {
			if !utf8.ValidString(s) {
				return nil, false
			}
		}
	}
	return v, true
}

// qstr is api.ts's str(req.query[k]): the value, or the first of repeated ones.
func qstr(v url.Values, k string) (string, bool) {
	vs, ok := v[k]
	if !ok || len(vs) == 0 {
		return "", false
	}
	return vs[0], true
}

// bstr is str() of a JSON value: a string, or an array's first string.
func bstr(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case []any:
		if len(x) > 0 {
			if s, ok := x[0].(string); ok {
				return s, true
			}
		}
	}
	return "", false
}

// limitParam is `Number(str(q[k])) || def` for a SQL LIMIT; ok=false for a
// value better-sqlite3 would bind as a REAL (a fraction, an infinity, past
// 2^53), whose error message the Go side does not reproduce.
func limitParam(v url.Values, k string, def int64) (int64, bool) {
	s, ok := qstr(v, k)
	if !ok {
		return def, true
	}
	n := jsonx.StringToNumber(s)
	if math.IsNaN(n) || n == 0 {
		return def, true
	}
	if n != math.Trunc(n) || math.Abs(n) > 1<<53 {
		return 0, false
	}
	return int64(n), true
}

// hasLoneSurrogate reports a JSON body Go cannot hold as JS does: a \uD800-
// \uDFFF escape (encoding/json turns lone ones into U+FFFD, where
// encodeURIComponent would throw). Pairs defer too; Node answers them.
func hasSurrogateEscape(body []byte) bool {
	s := strings.ToLower(string(body))
	for _, p := range []string{`\ud8`, `\ud9`, `\uda`, `\udb`, `\udc`, `\udd`, `\ude`, `\udf`} {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func requireQuery(k, msg string) router.Handler {
	return func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		v, ok := query(r)
		if !ok {
			return errDefer
		}
		if s, _ := qstr(v, k); s == "" {
			httpx.Error(w, r, 400, msg)
			return nil
		}
		return errDefer
	}
}

// requireBody answers the `if (!body.a || !body.b) 400` check of a route
// whose work stays in Node.
func (s *Service) requireBody(msg string, keys ...string) router.Handler {
	return func(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
		b, ok := httpx.JSONBody(r, body, over)
		if !ok {
			return errDefer
		}
		for _, k := range keys {
			if !jsonx.Truthy(b.Val(k)) {
				httpx.Error(w, r, 400, msg)
				return nil
			}
		}
		return errDefer
	}
}

// db returns the database when every table exists, else nil (defer).
func (s *Service) db(tables ...string) *sql.DB {
	if s.DB == nil {
		return nil
	}
	db := s.DB()
	if db == nil {
		return nil
	}
	for _, t := range tables {
		if ok, err := store.TableExists(db, t); err != nil || !ok {
			return nil
		}
	}
	return db
}

// rowsJSON reads rows as better-sqlite3's .all() does: one object per row,
// columns in order. A BLOB (a Buffer in Node) or an integer past 2^53 defers.
func rowsJSON(rows *sql.Rows) ([]any, error) {
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		o := jsonx.NewObject()
		for i, c := range cols {
			v, err := sqlValue(vals[i])
			if err != nil {
				return nil, err
			}
			o.Set(c, v)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func sqlValue(v any) (any, error) {
	switch x := v.(type) {
	case nil, string, float64:
		return x, nil
	case int64:
		if x > 1<<53 || x < -(1<<53) {
			return nil, errDefer
		}
		return x, nil
	case bool:
		if x {
			return int64(1), nil
		}
		return int64(0), nil
	}
	return nil, errDefer
}

// effect runs Node's follow-up of a Go write; a failure is logged (the row
// is already committed, as in Node, whose broadcast cannot fail the write).
func (s *Service) effect(invalidate *string, typ string, data any) error {
	if s.Effect != nil {
		return s.Effect(invalidate, typ, data)
	}
	if s.Bridge == nil {
		return errors.New("refs: no Node bridge")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := s.Bridge.RefsEffect(ctx, invalidate, typ, data)
	if err != nil {
		log.Printf("[refs] Node bridge: %v", err)
	}
	return err
}

func obj(kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

func canonical(u string) string {
	if c, _, ok := ParseURI(u); ok {
		return c
	}
	return u
}
