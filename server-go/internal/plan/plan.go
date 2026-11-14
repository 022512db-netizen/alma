// Package plan is the Go port of the Plan Weave routes of
// electron/server.ts (/api/plan*, the `alma plan` CLI's backend) and of
// the file engine behind them, electron/plan-weave.ts.
//
// A plan is files under <workspace>/.alma/plan/. While this group is on,
// the Go server is their only writer: Node's other user of the module
// (references/providers.ts) only reads them. Each mutation broadcasts
// plan_update on /ws/threads through Node's broadcastThreadSync (the
// go-bridge refs-effect hook) before the response, as Node does.
package plan

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "plan"

// Service serves the group.
type Service struct {
	DB     func() *sql.DB // nil until the database is open
	Bridge *nodebridge.Client
	Now    func() time.Time // tests

	mu sync.Mutex // Node runs one plan operation at a time
}

// Register adds the group's routes, in Node's order.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/plan", Group, true, s.get)
	r.Handle(http.MethodPost, "/api/plan", Group, true, s.set)
	r.Handle(http.MethodDelete, "/api/plan", Group, true, s.del)
	r.Handle(http.MethodGet, "/api/plan/block", Group, true, s.block)
	r.Handle(http.MethodPost, "/api/plan/claim", Group, true, s.claim)
	r.Handle(http.MethodPost, "/api/plan/submit", Group, true, s.submit)
	r.Handle(http.MethodPost, "/api/plan/review", Group, true, s.review)
	r.Handle(http.MethodPost, "/api/plan/resolve", Group, true, s.resolve)
	r.Handle(http.MethodPost, "/api/plan/blocked", Group, true, s.blocked)
	r.Handle(http.MethodPost, "/api/plan/reset", Group, true, s.reset)
	r.Handle(http.MethodPost, "/api/plan/archive", Group, true, s.archive)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// request is one call: params = {...req.query, ...req.body}.
type request struct {
	query  map[string]string
	body   *jsonx.Object // {} when there is none
	params *jsonx.Object
}

// parse reads the query and body as Express does, or defers what this
// port does not reproduce: a repeated query key (an array in req.query),
// an escape Node's querystring keeps but Go drops, a body that is not a
// plain JSON object, and a string Go cannot hold (a lone surrogate).
func parse(r *http.Request, body []byte, over bool) (*request, bool) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, false
	}
	rq := &request{query: map[string]string{}, params: jsonx.NewObject()}
	// Object key order of req.query is not observable here.
	for k, v := range q {
		if len(v) != 1 || k == "__proto__" {
			return nil, false
		}
		rq.query[k] = v[0]
	}
	for k, v := range rq.query {
		rq.params.Set(k, v)
	}
	switch {
	case len(body) == 0 && !over && r.Header.Get("Content-Encoding") == "":
		rq.body = jsonx.NewObject()
	default:
		o, ok := httpx.JSONBody(r, body, over)
		if !ok || loneSurrogate.Match(body) || o.Has("__proto__") {
			return nil, false
		}
		rq.body = o
	}
	for _, k := range rq.body.Keys() {
		rq.params.Set(k, rq.body.Val(k))
	}
	return rq, true
}

// bodyString is String(req.body?.k ?? ”): ok=false for a non-string
// value, whose String() is not reproduced.
func (rq *request) bodyString(k string) (string, bool) {
	switch v := rq.body.Val(k).(type) {
	case nil:
		return "", true
	case string:
		return v, true
	case bool, float64:
		return jsonx.ToString(v), true
	}
	return "", false
}

// absDir is path.resolve(dir) for a dir Node resolves the same way from
// any working directory; ok=false otherwise (relative, Windows UNC).
func absDir(dir string) (string, bool) {
	if !filepath.IsAbs(dir) {
		return "", false
	}
	if runtime.GOOS == "windows" && (strings.HasPrefix(dir, `\\`) || strings.HasPrefix(dir, "//")) {
		return "", false
	}
	return filepath.Clean(dir), true
}

// resolveRoot is resolvePlanRoot. ok=false defers.
func (s *Service) resolveRoot(ctx context.Context, dir, threadID any) (root string, found bool, err error) {
	d, dirOK := dir.(string)
	dirOK = dirOK && jsonx.TrimJS(d) != ""
	var abs string
	if dirOK {
		var ok bool
		if abs, ok = absDir(d); !ok {
			return "", false, errDefer
		}
		if r, ok := findPlanRoot(abs); ok {
			return r, true, nil
		}
	}
	if t, ok := threadID.(string); ok && jsonx.TrimJS(t) != "" {
		ws, err := s.threadWorkspaceDir(ctx, t)
		if err != nil {
			return "", false, err
		}
		if ws != "" {
			wabs, ok := absDir(ws)
			if !ok {
				return "", false, errDefer
			}
			if r, ok := findPlanRoot(wabs); ok {
				return r, true, nil
			}
			return ws, true, nil
		}
	}
	if dirOK && exists(abs) {
		return abs, true, nil
	}
	return "", false, nil
}

// threadWorkspaceDir is the thread's workspace path (its artifact
// workspace when artifacts are on), "" for none.
func (s *Service) threadWorkspaceDir(ctx context.Context, threadID string) (string, error) {
	if s.DB == nil || s.DB() == nil {
		return "", errDefer
	}
	db := s.DB()
	var enable sql.NullFloat64
	var artifactWS, ws sql.NullString
	err := db.QueryRowContext(ctx, `SELECT enable_artifacts, artifact_workspace_id, workspace_id FROM chat_threads WHERE id = ?`, threadID).
		Scan(&enable, &artifactWS, &ws)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", errDefer
	}
	id := ws.String
	if enable.Valid && enable.Float64 == 1 && artifactWS.String != "" {
		id = artifactWS.String
	}
	if id == "" {
		return "", nil
	}
	var p sql.NullString
	err = db.QueryRowContext(ctx, `SELECT "path" FROM workspaces WHERE id = ?`, id).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", errDefer
	}
	return p.String, nil
}

type action func(e *engine, threadID string) (any, error)

// handle is handlePlanApi.
func (s *Service) handle(w http.ResponseWriter, r *http.Request, body []byte, over bool, broadcast, claimOwner bool, pre func(rq *request) (action, bool)) error {
	rq, ok := parse(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	act, ok := pre(rq)
	if !ok {
		return httpx.ErrDefer
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, found, err := s.resolveRoot(r.Context(), rq.params.Val("dir"), rq.params.Val("threadId"))
	if err != nil {
		return httpx.ErrDefer
	}
	if !found {
		httpx.Error(w, r, 400, `Cannot resolve a workspace — pass "dir" (workspace path) or "threadId".`)
		return nil
	}
	e := &engine{root: root, now: s.now}
	if err := e.check(); err != nil {
		return httpx.ErrDefer
	}
	threadID := ""
	if t, ok := rq.params.Val("threadId").(string); ok && jsonx.TrimJS(t) != "" {
		threadID = t
	}
	result, err := func() (any, error) {
		if claimOwner {
			if err := e.claimOwnership(threadID); err != nil {
				return nil, err
			}
		}
		return act(e, threadID)
	}()
	if err != nil {
		var we *weaveError
		switch {
		case errors.As(err, &we):
			httpx.Error(w, r, we.status, we.msg)
		case errors.Is(err, errDefer):
			// Only reachable before a write: check() saw the same files.
			return httpx.ErrDefer
		default:
			log.Printf("[PlanWeave] API error: %v", err)
			httpx.Error(w, r, 500, "Error: "+err.Error())
		}
		return nil
	}
	if broadcast {
		s.broadcast(r.Context(), e, rq.params.Val("threadId"))
	}
	httpx.JSON(w, r, 200, result)
	return nil
}

// broadcast is broadcastPlanUpdate: plan_update on /ws/threads, errors
// logged.
func (s *Service) broadcast(ctx context.Context, e *engine, threadID any) {
	snap, err := e.snapshot()
	if err != nil {
		log.Printf("[PlanWeave] Failed to broadcast plan update: %v", err)
		return
	}
	d := jsonx.NewObject()
	if t, ok := threadID.(string); ok && t != "" {
		d.Set("threadId", t)
	} else {
		d.Set("threadId", nil)
	}
	d.Set("workspacePath", e.root)
	d.Set("snapshot", snap)
	if s.Bridge == nil {
		return
	}
	if err := s.Bridge.ThreadSync(ctx, "plan_update", d); err != nil {
		log.Printf("[PlanWeave] Failed to broadcast plan update: %v", err)
	}
}

func always(a action) func(*request) (action, bool) {
	return func(*request) (action, bool) { return a, true }
}

func (s *Service) get(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	return s.handle(w, r, body, over, false, false, always(func(e *engine, threadID string) (any, error) {
		if threadID != "" {
			return e.snapshotForThread(threadID)
		}
		return e.snapshot()
	}))
}

func (s *Service) set(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	return s.handle(w, r, body, over, true, false, func(rq *request) (action, bool) {
		force := rq.body.Val("force") == true
		input := rq.body.Val("plan")
		return func(e *engine, threadID string) (any, error) {
			m, err := validateManifest(input, e.iso())
			if err != nil {
				return nil, err
			}
			return e.setPlan(m, force, threadID)
		}, true
	})
}

func (s *Service) del(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	return s.handle(w, r, body, over, true, true, always(func(e *engine, _ string) (any, error) {
		if err := e.delete(); err != nil {
			return nil, err
		}
		o := jsonx.NewObject()
		o.Set("deleted", true)
		return o, nil
	}))
}

func (s *Service) block(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	return s.handle(w, r, body, over, false, false, func(rq *request) (action, bool) {
		ref := rq.query["ref"] // String(req.query.ref ?? '')
		return func(e *engine, _ string) (any, error) { return e.blockDetail(ref) }, true
	})
}

func (s *Service) claim(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	return s.handle(w, r, body, over, true, true, always(func(e *engine, _ string) (any, error) { return e.claimNext() }))
}

func (s *Service) submit(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	return s.handle(w, r, body, over, true, true, func(rq *request) (action, bool) {
		ref, ok1 := rq.bodyString("ref")
		report, ok2 := rq.bodyString("report")
		return func(e *engine, _ string) (any, error) { return e.submitResult(ref, report) }, ok1 && ok2
	})
}

func (s *Service) review(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	return s.handle(w, r, body, over, true, true, func(rq *request) (action, bool) {
		ref, ok1 := rq.bodyString("ref")
		notes, ok2 := rq.bodyString("notes")
		verdict := rq.body.Val("verdict")
		return func(e *engine, _ string) (any, error) { return e.submitReview(ref, verdict, notes) }, ok1 && ok2
	})
}

func (s *Service) resolve(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	return s.handle(w, r, body, over, true, true, func(rq *request) (action, bool) {
		report, ok := rq.bodyString("report")
		return func(e *engine, _ string) (any, error) { return e.resolveFeedback(report) }, ok
	})
}

func (s *Service) blocked(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	return s.handle(w, r, body, over, true, true, func(rq *request) (action, bool) {
		ref, ok := rq.bodyString("ref")
		blocked := rq.body.Val("blocked") != false
		var reason *string
		if v, isStr := rq.body.Val("reason").(string); isStr {
			reason = &v
		}
		return func(e *engine, _ string) (any, error) { return e.setBlocked(ref, blocked, reason) }, ok
	})
}

func (s *Service) reset(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	return s.handle(w, r, body, over, true, true, always(func(e *engine, _ string) (any, error) { return e.reset() }))
}

func (s *Service) archive(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	return s.handle(w, r, body, over, true, true, always(func(e *engine, _ string) (any, error) { return e.archive() }))
}
