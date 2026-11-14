package server

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/chromerelay"
	"github.com/yetone/alma/server-go/internal/router"
)

// chromeRelayChildEnv tells Node (ALMA_GO_CHROME_RELAY_URL) that the Go
// server owns the Chrome Relay's socket and token: chromeRelayManager then
// sends its requests through Go and mirrors the connection state (B37).
func chromeRelayChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_CHROME_RELAY_URL=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(chromerelay.Group) {
		out = append(out, "ALMA_GO_CHROME_RELAY_URL=http://127.0.0.1:"+strconv.Itoa(port))
	}
	return out
}
