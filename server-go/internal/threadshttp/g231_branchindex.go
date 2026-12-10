package threadshttp

// G231: a branch's copies are indexed in Go while Node is idle. Node's
// threads-rt index-messages runs indexInsertedMessage on each copy:
//
//   - syncGalleryImagesForMessage: the copy is a new id, its gallery rows
//     deleted (none); an assistant copy that mentions an image (one Node
//     may decode and index) is left to Node;
//   - updateFtsForMessage: Reindex (a row it leaves to Node goes there);
//   - a user-participation copy's `void indexMessageTimeClues`: timeClues,
//     in the background as Node's.
//
// The copies Go leaves go to Node in one index-messages call, as before.
// ALMA_NODE_BRANCH_INDEX=1 sends them all to Node.

import (
	"context"
	"database/sql"
	"log"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// indexCopies indexes the branch copies ids in Go where it can and
// returns the ones left to Node.
func (s *Service) indexCopies(ctx context.Context, db *sql.DB, ids []any) []any {
	if !s.rtIdle() || s.Reindex == nil || os.Getenv("ALMA_NODE_BRANCH_INDEX") == "1" {
		return ids
	}
	var rest []any
	for _, v := range ids {
		id, ok := v.(string)
		if !ok || !s.indexCopy(ctx, db, id) {
			rest = append(rest, v)
		}
	}
	if n := len(ids) - len(rest); n > 0 {
		log.Printf("[threads-g231] branch: %d of %d copies indexed in Go (Node idle)", n, len(ids))
	}
	return rest
}

// indexCopy is indexInsertedMessage(id); false = nothing done, Node's.
func (s *Service) indexCopy(ctx context.Context, db *sql.DB, id string) bool {
	row, err := messagesTable.One(db, `WHERE "id" = ?`, id)
	if err != nil || row == nil {
		return false
	}
	msg, ok := jsonx.AsObject(row.Val("message"))
	if !ok || (msg.Val("role") == "assistant" && strings.Contains(jsonx.MarshalString(msg), "image")) {
		return false
	}
	user, err := userParticipation(row)
	if err != nil || (user && s.IdleTimeClues == nil) {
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
	if user {
		s.timeClues(ctx, id, "threads-g231")
	}
	return true
}
