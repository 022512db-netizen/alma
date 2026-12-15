package herdr

// The scheduled-send routes (sched_send.go), the herdr counterpart of
// /api/threads/:id/scheduled-send; electron/herdr/index.ts serves the same:
//
//	GET    /api/herdr/scheduled-send?pane_id=  → {result: {text, at, created_at} | null}
//	PUT    /api/herdr/scheduled-send {pane_id, text, at} → {result}
//	DELETE /api/herdr/scheduled-send?pane_id=  → {cancelled}
//
// at is a ms epoch or an ISO 8601 time; one already past sends as soon as
// the agent is idle, which is how a client's Send Now works.

import (
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

func schedSendPane(r *http.Request, b *jsonx.Object) string {
	if b != nil {
		if p, _ := b.Val("pane_id").(string); p != "" {
			return p
		}
	}
	if q, ok := query(r); ok {
		if p := q["pane_id"]; p != "" {
			return p
		}
		return q["pane"]
	}
	return ""
}

func (s *Service) schedSends() *SendScheduler {
	if s.Runtime == nil {
		return nil
	}
	return s.Runtime.SchedSends
}

func (s *Service) getSchedSendRoute(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	pane := schedSendPane(r, nil)
	if pane == "" {
		rpcError(w, r, 400, "bad_request", "expected ?pane_id=")
		return nil
	}
	ss := s.schedSends()
	if ss == nil {
		return httpx.ErrDefer
	}
	o := jsonx.NewObject()
	if cur := ss.Get(pane); cur != nil {
		o.Set("result", cur.JSON())
	} else {
		o.Set("result", nil)
	}
	httpx.JSON(w, r, 200, o)
	return nil
}

func (s *Service) putSchedSendRoute(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := b88Body(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	pane := schedSendPane(r, b)
	if pane == "" {
		rpcError(w, r, 400, "bad_request", "expected {pane_id, text, at}")
		return nil
	}
	at, ok := ParseSchedSendAt(b.Val("at"))
	if !ok {
		rpcError(w, r, 400, "bad_request", "at must be a time (ms epoch or ISO 8601)")
		return nil
	}
	text, _ := b.Val("text").(string)
	ss := s.schedSends()
	if ss == nil {
		return httpx.ErrDefer
	}
	info, err := ss.Set(pane, text, at)
	if err != nil {
		rpcError(w, r, 400, "bad_request", err.Error())
		return nil
	}
	o := jsonx.NewObject()
	o.Set("result", info.JSON())
	httpx.JSON(w, r, 200, o)
	return nil
}

func (s *Service) deleteSchedSendRoute(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	var b *jsonx.Object
	if len(body) > 0 {
		b, _ = b88Body(r, body, over)
	}
	pane := schedSendPane(r, b)
	if pane == "" {
		rpcError(w, r, 400, "bad_request", "expected ?pane_id= or {pane_id}")
		return nil
	}
	ss := s.schedSends()
	if ss == nil {
		return httpx.ErrDefer
	}
	o := jsonx.NewObject()
	o.Set("cancelled", ss.Cancel(pane))
	httpx.JSON(w, r, 200, o)
	return nil
}
