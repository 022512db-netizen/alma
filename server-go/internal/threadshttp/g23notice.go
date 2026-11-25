package threadshttp

// G23: Node's half of a notice row Go wrote (threads-rt `notice-added`:
// indexInsertedMessage, then message_added with the enriched row) runs in
// Go while the lazy Node child is idle, as a routine's reply already does
// (cronPostIndexed): the gallery rows and FTS (Reindex), then the broadcast
// through ThreadSync (Go's hub while Node is idle). A row Reindex or the
// enricher leaves to Node, or a broadcast that fails, still asks Node.
// ALMA_NODE_GEN_LAZY_NOTICE=1 always asks Node.

import (
	"context"
	"database/sql"
	"log"
	"os"
)

// noticeAdded indexes and broadcasts the row id Go wrote in threadID.
func (s *Service) noticeAdded(ctx context.Context, db *sql.DB, threadID, id, tag string) {
	if s.NodeIdle != nil && s.NodeIdle() && os.Getenv("ALMA_NODE_GEN_LAZY_NOTICE") != "1" && s.Reindex != nil && s.ThreadSync != nil {
		if s.cronPostIndexed(ctx, db, threadID, id, s.ThreadSync) {
			log.Printf("[%s] thread %s: row %s indexed and broadcast in Go (Node idle)", tag, threadID, id)
			return
		}
	}
	if _, err := s.threadsRT(ctx, "notice-added", "threadId", threadID, "messageId", id); err != nil {
		log.Printf("[%s] thread %s: Node's index and broadcast of %s did not answer: %v", tag, threadID, id, err)
	}
}
