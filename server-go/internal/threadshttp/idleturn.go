package threadshttp

// G7 (d) step 7, the idle driver (server/idledrive.go): the pieces of
// handleGenerateResponse's user-message step a Node-less turn runs in Go,
// from electron/server.ts (the title kicked off from the user message,
// the archived chat's revive and the thread_updated after it).

import (
	"context"
	"database/sql"
	"log"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ScheduleSendTitle is scheduleThreadTitleGeneration(threadId,
// [uiMessage], { applyFallback: false }): the title from the user message
// alone. msg is the stored row's message (Node's goRow.message).
func (s *Service) ScheduleSendTitle(ctx context.Context, threadID string, msg any) string {
	if msg == nil {
		return ""
	}
	return s.scheduleTitle(ctx, threadID, []any{msg}, jsonx.Marshal(msg), true)
}

// ReviveOnSend is the step after a send's user message is saved: an
// archived chat comes back (revivePatch: the status it was archived from,
// else inbox; metadata only, updated_at kept), then thread_updated with
// the row either way. false: the thread could not be read or written.
func (s *Service) ReviveOnSend(ctx context.Context, threadID string) bool {
	db, err := s.db()
	if err != nil || threadID == "" {
		return false
	}
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		t, err := threadsTable.One(tx, `WHERE "id" = ?`, threadID)
		if err != nil || t == nil {
			return err
		}
		patch := revivePatch(t.Val("metadata"))
		if patch == nil {
			return nil
		}
		upd := jsonx.NewObject()
		upd.Set("metadata", patch)
		_, err = updateRow(tx, threadID, upd, true)
		return err
	})
	if err != nil {
		log.Printf("[threads-http] thread %s: revive on send: %v", threadID, err)
	}
	row, err := threadsTable.One(db, `WHERE "id" = ?`, threadID)
	if err != nil || row == nil {
		return false
	}
	s.broadcast(ctx, "thread_updated", row)
	return true
}

// revivePatch is thread-auto-archive.ts revivePatch: nil when the thread
// is not archived.
func revivePatch(metadata any) *jsonx.Object {
	meta, ok := jsonx.AsObject(metadata)
	if !ok {
		return nil
	}
	if st, _ := meta.Val("gtdStatus").(string); st != "archived" {
		return nil
	}
	from := "inbox"
	if f, ok := meta.Val("archivedFrom").(string); ok && f != "" && f != "archived" {
		from = f
	}
	p := jsonx.NewObject()
	p.Set("gtdStatus", from)
	p.Set("archivedFrom", nil)
	return p
}

// PresendPersisted is presendPersistCall's op persisted for a Node-less
// turn (Node holds no side of it to take the call): the clues' indexing
// and the indicator's (indexInsertedMessage), then
// broadcastCompactionPersisted — message_updated for each compacted row,
// message_added for the indicator.
func (s *Service) PresendPersisted(ctx context.Context, threadID, indicatorID string, compacted, clues []string) {
	db, err := s.db()
	if err != nil || s.ThreadSync == nil {
		log.Printf("[AutoCompact] thread %s: compaction persisted, but no database for its broadcasts", threadID)
		return
	}
	for _, id := range clues {
		s.timeClues(ctx, id, "AutoCompact")
	}
	for _, id := range compacted {
		row, ok := s.enrichedRow(ctx, db, id)
		if !ok {
			row = s.turnRowForBroadcast(ctx, db, id)
			ok = row != nil
		}
		if !ok {
			log.Printf("[AutoCompact] thread %s: gap: message_updated of the compacted row %s is not one Go broadcasts", threadID, id)
			continue
		}
		if err := s.ThreadSync(ctx, "message_updated", row); err != nil {
			log.Printf("[AutoCompact] thread %s: message_updated of %s: %v", threadID, id, err)
		}
	}
	if s.Reindex == nil || !s.cronPostIndexed(ctx, db, threadID, indicatorID, s.ThreadSync) {
		if _, err := s.threadsRT(ctx, "notice-added", "threadId", threadID, "messageId", indicatorID); err != nil {
			log.Printf("[AutoCompact] thread %s: Node's index and broadcast of %s did not answer: %v", threadID, indicatorID, err)
		}
	}
}
