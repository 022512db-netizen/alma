package herdr

// G23: POST /api/herdr/put (`alma herdr put`, a file placed into a pane's
// folder) while the lazy Node child is idle on a machine with no herdr:
// Node's hub is offline there, so its snapshot has no pane and the route
// answers its 404 after the body check. Everything else (the parts, the
// placing) is Node's. Kill switch ALMA_NODE_GEN_LAZY_HERDRINFO=1, with
// info and setup (server/g22_reads.go herdrIdle).

import (
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// put answers what Node's route answers before it holds any bytes, while
// Node is idle with no herdr; else Node's.
func (s *Service) put(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	if _, idle := s.idleReason(r.Context()); !idle {
		return httpx.ErrDefer
	}
	b, ok := b88Body(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	pane := ""
	if p, ok := b.Val("pane").(string); ok {
		pane = jsTrim(p)
	}
	raw, isStr := b.Val("name").(string)
	name, ok := uploadName(raw, isStr)
	if !ok {
		return httpx.ErrDefer
	}
	_, data := b.Val("data").(string)
	if pane == "" || name == "" || !data {
		rpcError(w, r, http.StatusBadRequest, "bad_request", "expected {pane, name, data: base64}")
		return nil
	}
	rpcError(w, r, http.StatusNotFound, "pane_not_found", "pane "+pane+" is not open")
	return nil
}
