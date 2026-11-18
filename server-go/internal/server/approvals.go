package server

import (
	"net/http"

	"github.com/coder/websocket"
)

// serveApprovalsWS is /ws/handoff/tool-approvals, behind the revoked-device
// check Node's upgrade handler runs.
func (s *Server) serveApprovalsWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	if s.revoked(r.Context(), r.Header) {
		_ = conn.Close(4403, "device_revoked")
		return
	}
	s.Approvals.Stream(r.Context(), conn)
}
