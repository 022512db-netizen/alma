package threadshttp

// G23: Node's half of an inject-test-message row Go wrote (threads-rt
// `inject-added`: indexInsertedMessage, then message_added with the row as
// getMessageById reads it, on /ws/memory through broadcastToClients) runs
// in Go while the lazy Node child is idle:
//
//   - syncGalleryImagesForMessage: the row's gallery_images rows deleted;
//     an assistant row that mentions an image (one Node may decode and
//     index) is left to Node;
//   - updateFtsForMessage: Reindex (a row it leaves to Node goes there);
//   - a user-participation row's `void indexMessageTimeClues`: timeClues,
//     in the background as Node's (asked only when IdleTimeClues is set);
//   - message_added on Go's /ws/memory channel.
//
// ALMA_NODE_GEN_LAZY_INJECT=1 always asks Node.

import (
	"context"
	"database/sql"
	"log"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// injectAdded indexes and broadcasts the inject-test-message row id.
func (s *Service) injectAdded(ctx context.Context, db *sql.DB, threadID, id string, userPart bool) {
	if s.NodeIdle != nil && s.NodeIdle() && os.Getenv("ALMA_NODE_GEN_LAZY_INJECT") != "1" && s.Reindex != nil && s.MemoryEvent != nil &&
		(!userPart || (s.IdleTimeClues != nil && s.rtIdle())) {
		if s.injectIndexed(ctx, db, id, userPart) {
			log.Printf("[threads-b97] inject thread %s: row %s indexed and broadcast in Go (Node idle)", threadID, id)
			return
		}
	}
	// A Node already up or waking takes the call on the threads bridge
	// without the handover wait an idle one's wake has (the bridge's Addr):
	// Node's message_added would go out before /ws/memory's upstream is in.
	// An idle Node is not waited for here (nothing starts it yet).
	if s.AwaitHandovers != nil && (s.NodeIdle == nil || !s.NodeIdle()) {
		s.AwaitHandovers(ctx)
	}
	if _, err := s.threadsRT(ctx, "inject-added", "threadId", threadID, "messageId", id); err != nil {
		log.Printf("[threads-b97] inject thread %s: Node's index and broadcast of %s did not answer: %v", threadID, id, err)
	}
}

// injectIndexed is indexInsertedMessage(id) and broadcastToClients(
// 'message_added', getMessageById(id)); false = nothing broadcast, Node's
// turn (an index step run twice rewrites the same rows).
func (s *Service) injectIndexed(ctx context.Context, db *sql.DB, id string, userPart bool) bool {
	row, err := messagesTable.One(db, `WHERE "id" = ?`, id)
	if err != nil || row == nil {
		return false
	}
	msg, ok := jsonx.AsObject(row.Val("message"))
	if !ok || (msg.Val("role") == "assistant" && strings.Contains(jsonx.MarshalString(msg), "image")) {
		return false
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM gallery_images WHERE message_id = ?`, id); err != nil {
		return false
	}
	handled, err := s.Reindex(ctx, db, id)
	if !handled {
		return false
	}
	if err != nil {
		log.Printf("Error updating FTS for message: %v", err)
	}
	if userPart {
		s.timeClues(ctx, id, "threads-b97")
	}
	s.MemoryEvent("message_added", row)
	return true
}
