package server

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/crystal"
	"github.com/yetone/alma/server-go/internal/refs"
	"github.com/yetone/alma/server-go/internal/router"
)

// crystalChildEnv tells Node (ALMA_GO_CRYSTAL_URL) that the Go server runs
// the crystal extractor: Node's turn end reports to it instead of
// scheduling its own (B21).
func crystalChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_CRYSTAL_URL=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(crystal.Group) {
		out = append(out, "ALMA_GO_CRYSTAL_URL=http://127.0.0.1:"+strconv.Itoa(port))
	}
	return out
}

// refsChildEnv tells Node (ALMA_GO_REFS_URL) that the Go server runs the
// scratch tray and its clock: Node's own 60 s sweep stays off (B21).
func refsChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_REFS_URL=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(refs.Group) {
		out = append(out, "ALMA_GO_REFS_URL=http://127.0.0.1:"+strconv.Itoa(port))
	}
	return out
}
