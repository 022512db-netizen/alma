package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/mobilerelay"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
)

// relayChildEnv tells Node (ALMA_GO_MOBILE_RELAY_URL) that the Go server
// owns the mobile relay connection (B17).
func relayChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_MOBILE_RELAY_URL=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(mobilerelay.Group) {
		out = append(out, "ALMA_GO_MOBILE_RELAY_URL=http://127.0.0.1:"+strconv.Itoa(port))
	}
	return out
}

// dialNodeWS opens a WebSocket on Node itself with the bridge secret (the
// handoff subscriptions an E2E tunnel bridges; Node serves them only to us).
func (s *Server) dialNodeWS(ctx context.Context, path string) (*websocket.Conn, *http.Response, error) {
	addr := s.Child.Addr()
	if addr == "" {
		return nil, nil, context.Canceled
	}
	h := http.Header{}
	h.Set(nodebridge.SecretHeader, s.Secret)
	return websocket.Dial(ctx, "ws://"+addr+path, &websocket.DialOptions{HTTPHeader: h})
}
