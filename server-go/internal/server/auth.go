package server

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/claudesub"
	"github.com/yetone/alma/server-go/internal/copilot"
	"github.com/yetone/alma/server-go/internal/router"
)

// authChildEnv tells Node which subscription token stores the Go server
// owns (server-go/PLAN.md "B16"): ALMA_GO_CLAUDE_SUB_URL and
// ALMA_GO_COPILOT_URL point at this server, and Node's services then ask
// it over the bridge instead of touching their files.
func authChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_CLAUDE_SUB_URL=") && !strings.HasPrefix(kv, "ALMA_GO_COPILOT_URL=") {
			out = append(out, kv)
		}
	}
	url := "http://127.0.0.1:" + strconv.Itoa(port)
	if r.Enabled(claudesub.Group) {
		out = append(out, "ALMA_GO_CLAUDE_SUB_URL="+url)
	}
	if r.Enabled(copilot.Group) {
		out = append(out, "ALMA_GO_COPILOT_URL="+url)
	}
	return out
}
