package server

import (
	"strings"

	"github.com/yetone/alma/server-go/internal/acphost"
	"github.com/yetone/alma/server-go/internal/router"
)

// acpChildEnv is B102's flag: ALMA_GO_ACP_URL tells Node that ACP turns and
// sessions are Go's. It needs Go turns: an ACP agent lives where its turns
// stream.
func acpChildEnv(env []string, r *router.Registry, goTurns bool, port int) []string {
	if goTurns {
		return urlChildEnv(env, r, acphost.Group, "ALMA_GO_ACP_URL", port)
	}
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_ACP_URL=") {
			out = append(out, kv)
		}
	}
	return out
}
