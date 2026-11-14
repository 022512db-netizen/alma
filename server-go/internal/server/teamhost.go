package server

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/teamhost"
)

// teamChildEnv tells Node (ALMA_GO_TEAM_HOST_URL) that the Go server owns
// the team member listener and the team relay tunnel (B18).
func teamChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_TEAM_HOST_URL=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(teamhost.Group) {
		out = append(out, "ALMA_GO_TEAM_HOST_URL=http://127.0.0.1:"+strconv.Itoa(port))
	}
	return out
}
