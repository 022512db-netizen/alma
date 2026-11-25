package server

import (
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// G23: the rest of the PiP routes a Node not started yet answers from an
// empty stack (no presentation, no panel window); present and
// computer-use-activity open the panel and stay Node's.
func (s *Server) registerPipIdleG23(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/pip/frame", pipIdleGroup, false, s.pipFrame)
	r.Handle(http.MethodPost, "/api/pip/move", pipIdleGroup, true, s.pipMove)
}

// GET /api/pip/frame: pipFrameFor finds no item.
func (s *Server) pipFrame(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !s.idleFor("PIP") {
		return httpx.ErrDefer
	}
	o := jsonx.NewRecord(2)
	o.Set("success", false)
	o.Set("error", "No such PIP item")
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// POST /api/pip/move: movePipStack with no panel window moves nothing.
func (s *Server) pipMove(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	if !s.idleFor("PIP") {
		return httpx.ErrDefer
	}
	in, ok := pipBody(r, b, over)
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
