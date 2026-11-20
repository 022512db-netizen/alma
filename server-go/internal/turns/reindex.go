package turns

import (
	"context"
	"log"
	"os"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// rowReindexInGo is false under the kill switch ALMA_NODE_ROW_REINDEX=1.
func rowReindexInGo() bool { return os.Getenv("ALMA_NODE_ROW_REINDEX") != "1" }

// reindex is the settle-time search reindex of the turn's row id (Node's
// row op "reindex": reindexMessageSearchIndex). Go writes the FTS entry and
// reference links itself (Runner.RowReindex, msgindex.Reindex) and asks Node
// only under the kill switch, without the row's id, DB or RowReindex, or on
// msgindex.ErrNode.
func (t *turn) reindex(site, id string) {
	if _, sub := t.r.Bridge.(*subagentBridge); !sub && rowReindexInGo() && id != "" && t.r.DB != nil && t.r.RowReindex != nil {
		if db := t.r.DB(); db != nil {
			ctx, cancel := context.WithTimeout(context.Background(), bridgeCallTimeout)
			inGo, err := t.r.RowReindex(ctx, db, id)
			cancel()
			if inGo {
				if err != nil {
					log.Printf("[turns] turn %s: %s reindex in Go: %v", t.p.TurnID, site, err)
				} else {
					log.Printf("[turns] turn %s: %s reindex of %s in Go", t.p.TurnID, site, id)
				}
				return
			}
			log.Printf("[turns] turn %s: %s reindex of %s deferred to Node", t.p.TurnID, site, id)
		}
	}
	if _, err := t.row(nodebridge.RowReindex, nil, false); err != nil {
		log.Printf("[turns] turn %s: %s reindex: %v", t.p.TurnID, site, err)
	}
}
