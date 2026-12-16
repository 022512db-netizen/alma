package pip

// routes.go is the /api/pip/* routes and POST /api/iab/pip/:action, as
// electron/server.ts serves them headless.

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Register adds the routes under group.
func (s *Service) Register(r *router.Registry, group string) {
	r.Handle(http.MethodGet, "/api/pip/frame", group, false, s.frame)
	r.Handle(http.MethodGet, "/api/pip/state", group, false, s.state)
	r.Handle(http.MethodPost, "/api/pip/present", group, true, s.present)
	r.Handle(http.MethodPost, "/api/pip/invalidate", group, true, s.invalidate)
	r.Handle(http.MethodPost, "/api/pip/hide", group, true, s.hide)
	r.Handle(http.MethodPost, "/api/pip/computer-use-activity", group, true, s.activity)
	r.Handle(http.MethodPost, "/api/pip/move", group, true, s.move)
	r.Handle(http.MethodPost, "/api/iab/pip/:action", group, true, s.iabAction)
}

// bodyless is a GET with no body (express.json reads one even on a GET,
// and may refuse it).
func bodyless(r *http.Request) bool {
	if r.ContentLength > 0 {
		return false
	}
	n, _ := io.ReadFull(r.Body, make([]byte, 1))
	return n == 0
}

// bodyOf is express.json()'s req.body, {} for none: ok=false for a body it
// would refuse or read in a way this port does not (encoded, oversized,
// malformed, not an object), which goes to Node.
func bodyOf(r *http.Request, b []byte, over bool) (*jsonx.Object, bool) {
	if over || r.Header.Get("Content-Encoding") != "" {
		return nil, false
	}
	if len(b) == 0 {
		return jsonx.NewObject(), true
	}
	if o, ok := httpx.JSONBody(r, b, over); ok {
		return o, true
	}
	mt, _, _ := strings.Cut(strings.ToLower(r.Header.Get("Content-Type")), ";")
	if strings.TrimSpace(mt) != "application/json" {
		return jsonx.NewObject(), true // not express.json's to read
	}
	return nil, false
}

// val is a body field: undefined when absent.
func val(b *jsonx.Object, k string) any {
	if v, ok := b.Get(k); ok {
		return v
	}
	return undefined
}

func (s *Service) state(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !bodyless(r) {
		return httpx.ErrDefer
	}
	httpx.JSON(w, r, http.StatusOK, s.State())
	return nil
}

func (s *Service) frame(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !bodyless(r) {
		return httpx.ErrDefer
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return httpx.ErrDefer // querystring's lenient decoding
	}
	id := strings.Join(q["item"], ",") // String(req.query.item || "")
	httpx.JSON(w, r, http.StatusOK, s.Frame(id))
	return nil
}

func (s *Service) present(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	in, ok := bodyOf(r, b, over)
	if !ok {
		return httpx.ErrDefer
	}
	id, kind := val(in, "id"), val(in, "kind")
	if !truthy(id) || (kind != "browser" && kind != "computer") {
		httpx.Error(w, r, http.StatusBadRequest, `id and kind ("browser" | "computer") are required`)
		return nil
	}
	label := val(in, "label")
	if !truthy(label) {
		label = "Browser"
		if kind == "computer" {
			label = "Screen"
		}
	}
	args := newRecord()
	args.set("id", id)
	args.set("kind", kind)
	args.set("label", label)
	args.set("threadId", val(in, "threadId"))
	args.set("workspace", val(in, "workspace"))
	args.set("displayId", val(in, "displayId"))
	s.mu.Lock()
	s.upsertLocked(args)
	o := jsonx.NewRecord(3)
	o.Set("ok", true)
	o.Set("activeItemId", s.active)
	o.Set("items", s.listLocked())
	s.mu.Unlock()
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func (s *Service) invalidate(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	in, ok := bodyOf(r, b, over)
	if !ok {
		return httpx.ErrDefer
	}
	id, thread := val(in, "id"), val(in, "threadId")
	s.mu.Lock()
	switch {
	case truthy(id):
		s.invalidateLocked(jsonx.ToString(id))
	case truthy(thread):
		s.invalidateThreadLocked(jsonx.ToString(thread))
	default:
		s.mu.Unlock()
		httpx.Error(w, r, http.StatusBadRequest, "id or threadId is required")
		return nil
	}
	o := jsonx.NewRecord(2)
	o.Set("ok", true)
	o.Set("items", s.listLocked())
	s.mu.Unlock()
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func (s *Service) hide(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	if _, ok := bodyOf(r, b, over); !ok {
		return httpx.ErrDefer
	}
	s.Hide()
	o := jsonx.NewRecord(2)
	o.Set("ok", true)
	o.Set("open", false)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func (s *Service) activity(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	in, ok := bodyOf(r, b, over)
	if !ok {
		return httpx.ErrDefer
	}
	var a Activity
	if v, ok := in.Val("bundle").(string); ok {
		a.Bundle = v
	}
	if v, ok := in.Val("pid").(float64); ok {
		a.Pid = v
	}
	s.NoteActivity(r.Context(), a)
	o := jsonx.NewRecord(1)
	o.Set("ok", true)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// move is movePipStack with no panel window: nothing moves.
func (s *Service) move(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	in, ok := bodyOf(r, b, over)
	if !ok {
		return httpx.ErrDefer
	}
	_, xok := in.Val("x").(float64)
	_, yok := in.Val("y").(float64)
	if !xok || !yok {
		httpx.Error(w, r, http.StatusBadRequest, "x and y (numbers) are required")
		return nil
	}
	o := jsonx.NewRecord(2)
	o.Set("moved", false)
	o.Set("bounds", nil)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func browserItemID(ws any) string {
	if ws == undefined {
		return "browser:sole"
	}
	return "browser:" + jsonx.ToString(ws)
}

// iabAction is POST /api/iab/pip/:action (show, hide, toggle, status): the
// in-app browser's mirror in the stack. When a native desktop host is
// connected, show/hide/toggle/status forward to it so PiP reflects the real
// floating window; otherwise the headless server handles it locally.
func (s *Service) iabAction(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	in, ok := bodyOf(r, b, over)
	if !ok {
		return httpx.ErrDefer
	}
	action := router.Param(r, "action")
	if s.opts.IabPipHost != nil {
		switch action {
		case "show", "hide", "toggle", "status":
			if status, out, handled := s.opts.IabPipHost(r.Context(), action, in); handled {
				httpx.JSON(w, r, status, out)
				return nil
			}
		}
	}
	ws := val(in, "workspace")
	if !truthy(ws) {
		ws = undefined // || soleWorkspaceId(): the headless server binds no browser
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch action {
	case "show", "toggle":
		args := newRecord()
		args.set("id", browserItemID(ws))
		args.set("kind", "browser")
		args.set("label", "Browser")
		args.set("threadId", undefined)
		args.set("workspace", ws)
		s.upsertLocked(args)
	case "hide":
		s.hidePreviewLocked()
	}
	o := jsonx.NewRecord(2)
	o.Set("open", false)
	for _, it := range s.listLocked() {
		if rec := it.(*jsonx.Object); rec.Val("kind") == "browser" {
			if v, ok := rec.Get("workspace"); ok {
				o.Set("workspace", v)
			}
			break
		}
	}
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// hidePreviewLocked is hidePreviewPip.
func (s *Service) hidePreviewLocked() {
	var ids []any
	for _, k := range s.order {
		if it := s.items[k]; it.get("kind") == "browser" {
			ids = append(ids, it.get("id"))
		}
	}
	if len(ids) == 0 {
		s.hideLocked()
		return
	}
	for _, id := range ids {
		s.invalidateLocked(id)
	}
}

// Enabled reads settings.computerUsePipEnabled from stored settings (an
// unreadable store counts as on).
func Enabled(stored func(ctx context.Context) (*jsonx.Object, error)) func(ctx context.Context) bool {
	return func(ctx context.Context) bool {
		st, err := stored(ctx)
		if err != nil || st == nil {
			return true
		}
		return st.Val("computerUsePipEnabled") != false
	}
}
