package threadshttp

import (
	"context"
	"database/sql"
	"errors"
	"log"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgtree"
)

// ErrCronPostDefer is CronPost's "nothing written, Node posts it".
var ErrCronPostDefer = errors.New("cron post: Node posts it")

// CronPost is server.ts cronPostToThread (G10b): a routine's reply joins
// its conversation as one assistant message, appended to the active path
// in one transaction, indexed and broadcast (message_added) here. The
// reply notification — window focus, the OS banner, the phone push — is
// Electron's: notify hands it the new row (the bridge socket's
// reply_notify, after the broadcast).
//
// The id is nil (Node's null) when the thread is gone, generating, or busy
// in Go's registry (Node's threadBusy is the mirror of it).
// ErrCronPostDefer: nothing was written, Node posts it.
func (s *Service) CronPost(ctx context.Context, threadID, text string, meta *jsonx.Object, replyTo any,
	push func(ctx context.Context, typ string, data any) error, notify func(ctx context.Context, threadID, messageID string) error) (any, error) {
	if s.Busy == nil || s.BeginWrite == nil || s.Reindex == nil || push == nil || notify == nil {
		return nil, ErrCronPostDefer
	}
	db, err := s.db()
	if err != nil {
		return nil, ErrCronPostDefer
	}
	var gen sql.NullInt64
	switch err := db.QueryRowContext(ctx, `SELECT "is_generating" FROM "chat_threads" WHERE "id" = ?`, threadID).Scan(&gen); {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, ErrCronPostDefer
	}
	if gen.Int64 != 0 || s.Busy(threadID) {
		return nil, nil
	}
	end, ok := s.BeginWrite(threadID)
	if !ok {
		return nil, nil
	}
	defer end()

	// A check-in is Alma texting first: a plain message, not a routine card.
	checkIn := jsonx.Truthy(meta.Val("checkIn"))
	var personal any = meta
	if checkIn {
		p := jsonx.NewObject()
		p.Set("type", "message")
		if v, ok := meta.Get("jobId"); ok {
			p.Set("jobId", v)
		}
		personal = p
	}
	metadata := jsonx.NewObject()
	metadata.Set("personal", personal)
	if !checkIn {
		// The message that asked for the routine, so its result says which one it is.
		quote, why := normalizeReplyTo(replyTo)
		if why != "" {
			return nil, ErrCronPostDefer
		}
		if quote != nil {
			metadata.Set("replyTo", quote)
		}
	}
	uiID := dbrow.NewID()
	id := threadID + "--" + uiID
	part := jsonx.NewObject()
	part.Set("type", "text")
	part.Set("text", text)
	msg := jsonx.NewObject()
	msg.Set("id", uiID)
	msg.Set("role", "assistant")
	msg.Set("parts", []any{part})
	if err := msgtree.Insert(ctx, db, msgtree.Request{
		ThreadID: threadID,
		Row: msgtree.Row{
			ID:       id,
			Message:  jsonx.MarshalString(msg),
			Metadata: jsonx.MarshalString(metadata),
			SlotID:   id,
		},
		AppendToActivePath: true,
		ParentFromPath:     true,
		KeepDepth:          true, // addMessage's default depth, 0
		RequireIdle:        true,
		Role:               "assistant",
	}); err != nil {
		// ErrDefer (generating by now), or the transaction rolled back:
		// nothing was written.
		log.Printf("[cron-go] post thread %s: Go deferred the write (%v), Node posts", threadID, err)
		return nil, ErrCronPostDefer
	}
	log.Printf("[cron-go] post thread %s: Go wrote row %s", threadID, id)
	if !s.cronPostIndexed(ctx, db, threadID, id, push) {
		// Node's notice-added: indexInsertedMessage + the broadcast.
		if _, err := s.threadsRT(ctx, "notice-added", "threadId", threadID, "messageId", id); err != nil {
			log.Printf("[cron-go] post thread %s: Node's index and broadcast of %s did not answer: %v", threadID, id, err)
		}
	}
	if err := notify(ctx, threadID, id); err != nil {
		log.Printf("[cron-go] post thread %s: reply notification of %s: %v", threadID, id, err)
	}
	return id, nil
}

// cronPostIndexed is addMessage's gallery sync and FTS update, then the
// message_added broadcast; false = Node does them.
func (s *Service) cronPostIndexed(ctx context.Context, db *sql.DB, threadID, id string, push func(ctx context.Context, typ string, data any) error) bool {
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
	row, ok := s.enrichedRow(ctx, db, id)
	if !ok {
		return false
	}
	if err := push(ctx, "message_added", row); err != nil {
		log.Printf("[cron-go] post thread %s: message_added of %s: %v — Node broadcasts it", threadID, id, err)
		return false
	}
	return true
}
