// Package planmode is the Go port of the plan-mode routes of
// electron/server.ts (/api/plan-mode, electron/tools/planState.ts).
//
// Plan mode is one process-wide flag with the time it was entered. In
// Node it lives in module state that only these three routes touch (the
// enterPlanMode/exitPlanMode tools that also import it are not registered
// with any agent), so the Go server owns it outright: Node's copy is never
// read while the group is on.
package planmode

import (
	"net/http"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "plan-mode"

// State is the plan-mode flag.
type State struct {
	mu     sync.Mutex
	active bool
	since  *string
	now    func() time.Time
}

func (s *State) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// Get is getPlanModeState.
func (s *State) Get() (bool, *string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active, s.since
}

// Enter is enterPlanMode: an earlier since is kept.
func (s *State) Enter() (bool, *string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active = true
	if s.since == nil {
		v := s.clock().UTC().Format("2006-01-02T15:04:05.000Z")
		s.since = &v
	}
	return s.active, s.since
}

// Exit is exitPlanMode: it reports the since it clears.
func (s *State) Exit() (bool, *string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active = false
	last := s.since
	s.since = nil
	return s.active, last
}

// Register adds the group's routes, in Node's order.
func Register(r *router.Registry) {
	st := &State{}
	r.Handle(http.MethodGet, "/api/plan-mode", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		a, since := st.Get()
		httpx.JSON(w, r, 200, view(a, since, ""))
		return nil
	})
	r.Handle(http.MethodPost, "/api/plan-mode/enter", Group, true, func(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
		if !bodyIgnorable(r, body, over) {
			return httpx.ErrDefer
		}
		a, since := st.Enter()
		httpx.JSON(w, r, 200, view(a, since, "Plan mode activated."))
		return nil
	})
	r.Handle(http.MethodPost, "/api/plan-mode/exit", Group, true, func(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
		if !bodyIgnorable(r, body, over) {
			return httpx.ErrDefer
		}
		a, since := st.Exit()
		httpx.JSON(w, r, 200, view(a, since, "Plan mode exited."))
		return nil
	})
}

// bodyIgnorable: the routes ignore the body, but Express's global parsers
// still run (and 400/413 on a bad one), so only an empty body or a plain
// JSON object is answered here.
func bodyIgnorable(r *http.Request, body []byte, over bool) bool {
	if len(body) == 0 && !over && r.Header.Get("Content-Encoding") == "" {
		return true
	}
	_, ok := httpx.JSONBody(r, body, over)
	return ok
}

func view(active bool, since *string, msg string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("active", active)
	if since == nil {
		o.Set("since", nil)
	} else {
		o.Set("since", *since)
	}
	if msg != "" {
		o.Set("message", msg)
	}
	return o
}
