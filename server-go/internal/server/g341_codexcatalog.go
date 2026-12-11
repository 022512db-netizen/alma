package server

import (
	"context"
	"os"

	"github.com/yetone/alma/server-go/internal/providers"
)

// codexCatalogIdle is the database init's backfillCodexAcpFast for a
// Node-less launch (G341): Codex models get Fast and their thinking depths
// from Codex's own catalog before they have run a turn. A Node woken later
// runs its own, which then finds nothing to do. ALMA_NODE_CODEX_CATALOG=1
// leaves it to Node.
func (s *Server) codexCatalogIdle(ctx context.Context) {
	if s.Providers == nil || os.Getenv("ALMA_NODE_CODEX_CATALOG") == "1" {
		return
	}
	s.Providers.BackfillCodexCatalog(ctx, providers.CodexCatalogPath(s.nodeGetenv("CODEX_HOME"), s.nodeHome()))
}
