package server

// G205: the WebRTC bridge window's page (GET /iab-rtc-bridge) and its
// socket (/ws/iab-rtc-bridge). iab-rtc-bridge.ts serves the page and takes
// the socket only for its own per-run token, which it hands to nobody but
// the hidden BrowserWindow it loads the page in, and the headless server
// has no such window (the native app is the bridge itself). Every request
// that reaches the server therefore gets Node's refusal: 403 with no body,
// or the socket closed 4403 "bad bridge token". Go answers both without
// starting Node. Kill switch ALMA_NODE_IAB_RTC_PAGE=1.

import (
	"net/http"
	"os"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/iabhost"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/terminal"
)

const (
	iabRTCPagePath   = "/iab-rtc-bridge"
	iabRTCSocketPath = "/ws/iab-rtc-bridge"
)

func iabRTCPageOn() bool { return os.Getenv("ALMA_NODE_IAB_RTC_PAGE") != "1" }

// registerIabRTCPage adds GET /iab-rtc-bridge.
func registerIabRTCPage(r *router.Registry) {
	if !iabRTCPageOn() {
		return
	}
	r.Handle(http.MethodGet, iabRTCPagePath, iabhost.Group, false, iabRTCPage)
}

// iabRTCPage is res.status(403).end(): page(token) is null for any token
// but the hidden window's.
func iabRTCPage(w http.ResponseWriter, _ *http.Request, _ []byte, _ bool) error {
	h := w.Header()
	httpx.Common(h)
	h.Set("Content-Length", "0")
	w.WriteHeader(http.StatusForbidden)
	return nil
}

// iabRTCSocket closes /ws/iab-rtc-bridge 4403 as attachBridgeSocket's
// false does; false leaves the socket to Node (another path, the kill
// switch, or a revoked device, which Node closes first).
func (s *Server) iabRTCSocket(w http.ResponseWriter, r *http.Request) bool {
	if terminal.Pathname(r.RequestURI) != iabRTCSocketPath || !iabRTCPageOn() {
		return false
	}
	if s.revoked(r.Context(), r.Header) {
		return false
	}
	if isPhoneRequest(r.Header) {
		s.Bridge.PhoneSeen()
	}
	refuseIabRTCSocket(w, r)
	return true
}

func refuseIabRTCSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // like the ws package: any Origin
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	// Close writes the frame, then reads until the peer's (5s at most).
	_ = conn.Close(4403, "bad bridge token")
}
