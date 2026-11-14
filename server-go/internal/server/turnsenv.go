package server

import (
	"strings"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/threads"
)

// turnsChildEnv decides whether Go streams chat turns (B3) and tells the
// Node child: ALMA_GO_TURNS=1 when nodebridge.TurnsEnabled and the threads
// group (the bridge socket turns arrive on) is Go's, else no variable,
// which Node reads as off.
func turnsChildEnv(env []string, r *router.Registry) ([]string, bool) {
	on := nodebridge.TurnsEnabled() && r.Enabled(threads.Group)
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_TURNS=") {
			out = append(out, kv)
		}
	}
	if on {
		out = append(out, "ALMA_GO_TURNS=1")
	}
	return out, on
}
