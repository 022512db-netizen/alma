package server

// G155: GET /api/lead/all while the Node child is idle, for a store in
// which nothing leads. The desktop asks it at launch for the sidebar's
// lead marks, and each ask woke Node, whose LeadService.all() then
// answered { leads: [] }: a lead shows only while it is active or has a
// thread not archived. Go answers that from leads.json as load() reads it;
// a lead that would show is Node's (its threads' live states and the
// sweep that keeps them are Node's).

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

func (s *Server) registerLeadAllIdle(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/lead/all", g22IdleGroup, false, s.leadAllIdle)
}

func (s *Server) leadAllIdle(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !s.idleFor("LEADS") {
		return httpx.ErrDefer
	}
	if !noLeadShownIdle(filepath.Join(userConfigDir("leads"), "leads.json")) {
		return httpx.ErrDefer
	}
	o := jsonx.NewRecord(1)
	o.Set("leads", []any{})
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// noLeadShownIdle: all() lists no lead from this store. false where one
// would show or where Node reads the store otherwise (or throws).
func noLeadShownIdle(file string) bool {
	raw, err := os.ReadFile(file)
	if err != nil {
		return os.IsNotExist(err) // no store: no leads
	}
	v, err := jsonx.Parse(raw)
	if err != nil {
		return true // load() warns and keeps none
	}
	st, _ := jsonx.AsObject(v)
	if st == nil {
		return true // no object, or an array (no .leads): none
	}
	leads, _ := jsonx.AsObject(st.Val("leads"))
	if leads == nil {
		if l, isArr := st.Val("leads").([]any); isArr {
			return len(l) == 0 // Object.values of an array: Node's
		}
		return true // no leads object: load() keeps none
	}
	v1 := st.Val("version") != float64(2)
	for _, k := range leads.Keys() {
		l, _ := jsonx.AsObject(leads.Val(k))
		if l == nil {
			return false // l.active threw (or an array: Node's)
		}
		ref, isStr := l.Val("ref").(string)
		if v1 && !isStr {
			return false // l.ref.startsWith threw
		}
		active := jsonx.Truthy(l.Val("active"))
		if v1 && strings.HasPrefix(ref, "herdr:") {
			active = false // load() turns a version-1 herdr lead off
		}
		if active {
			return false
		}
		children, isArr := l.Val("children").([]any)
		if !isArr {
			return false
		}
		for _, c := range children {
			co, _ := jsonx.AsObject(c)
			if co == nil || !jsonx.Truthy(co.Val("archived")) {
				return false
			}
		}
	}
	return true
}
