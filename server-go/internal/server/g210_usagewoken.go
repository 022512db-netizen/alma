package server

// G210: usage pricing stays in Go after Node wakes. G22/G172 priced in Go
// only while Node was idle, because Node's plugin provider registry fills
// in once Node runs. A lookup that names no plugin (no model and no
// provider id starting with "plugin:", ProviderRegistry.isPluginProvider)
// reads only what Go reads too: the models.dev price list, the providers
// table and the user's overrides. So GET /api/usage/stats and a personal
// reply's cost are priced in Go whether Node is up or not; a lookup with a
// plugin goes to Node while it runs (its registry names the plugin and its
// SDK type).
//
// Kill switch ALMA_NODE_USAGE_WOKEN=1: Node prices once it is up, as
// before; ALMA_NODE_GEN_LAZY_USAGE=1 keeps all of it in Node.

import (
	"os"
	"strings"
)

const usageWokenKill = "ALMA_NODE_USAGE_WOKEN"

// usageInGo: Go prices this lookup.
func (s *Server) usageInGo(models, providerIDs []string) bool {
	if !lazyIdleOn("USAGE") || s.Caps == nil {
		return false
	}
	if s.nodeIdle() {
		return true
	}
	if os.Getenv(usageWokenKill) == "1" {
		return false
	}
	for _, list := range [][]string{models, providerIDs} {
		for _, id := range list {
			if strings.HasPrefix(id, "plugin:") {
				return false
			}
		}
	}
	return true
}
