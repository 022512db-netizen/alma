package server

import (
	"github.com/yetone/alma/server-go/internal/rearview"
	"github.com/yetone/alma/server-go/internal/router"
)

// rearviewOwned says whether the Go server owns the rearview ledger
// (go-bridge(rearview ledger)): while the rearview group is Go's, unless
// ALMA_NODE_REARVIEW_LEDGER=1.
func rearviewOwned(r *router.Registry) bool {
	return r.Enabled(rearview.Group) && rearview.LedgerEnabled()
}

// rearviewChildEnv tells Node (ALMA_GO_REARVIEW_URL) that the Go server
// owns the rearview ledger: electron/rearview.ts then forwards its chain
// marks and asks before it reads.
func rearviewChildEnv(env []string, r *router.Registry, port int) []string {
	if !rearviewOwned(r) {
		r = router.New("off")
	}
	return urlChildEnv(env, r, rearview.Group, "ALMA_GO_REARVIEW_URL", port)
}
