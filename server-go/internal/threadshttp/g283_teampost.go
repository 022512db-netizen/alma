package threadshttp

import (
	"context"
	"log"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TeamPostAdded is team-host-rt submit-added in Go (G283: Node idle): the
// row id Go wrote for a member's post in threadID is indexed
// (indexInsertedMessage: the gallery sync, the FTS row, a user
// participation's time clues) and broadcast as message_added
// (enrichMessageForBroadcast) through push. false: nothing was broadcast,
// Node's turn (an index step run twice rewrites the same rows).
func (s *Service) TeamPostAdded(ctx context.Context, threadID, id string, userPart bool, push func(ctx context.Context, typ string, data any) error) bool {
	if s.Reindex == nil || push == nil || userPart && (s.IdleTimeClues == nil || !s.rtIdle()) {
		return false
	}
	db, err := s.db()
	if err != nil {
		return false
	}
	row, err := messagesTable.One(db, `WHERE "id" = ?`, id)
	if err != nil || row == nil || row.Val("threadId") != threadID {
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
		s.timeClues(ctx, id, "team-host")
	}
	enriched, ok := s.enrichedRow(ctx, db, id)
	if !ok {
		return false
	}
	if err := push(ctx, "message_added", enriched); err != nil {
		log.Printf("[team-host] submit %s: message_added of %s: %v — Node broadcasts it", threadID, id, err)
		return false
	}
	log.Printf("[team-host] submit %s: row %s indexed and broadcast in Go (Node idle)", threadID, id)
	return true
}
