package threadshttp

// G5c: the write an after-turn pipeline of a Go turn ends with
// (internal/afterturn): updateMessageMetadata(id, patch) — the spread merge
// and updated_at in one transaction, the time-clue indexing of a user
// participation — then extractAndPersistImages and enrichMessageForBroadcast
// for the message_updated broadcast, as finalizeTurn's .then handlers do.
//
// Node writes it instead (ErrDefer, nothing written) for a row whose
// columns hold a lone surrogate, a message extractAndPersistImages or the
// renderer slim could rewrite (a file part, an image output), a metadata or
// usage value the spreads would read differently, a patch that carries
// usage, and a failed transaction.

import (
	"context"
	"database/sql"
	"log"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// UpdateMessageMetadata merges patch into message id's metadata and
// broadcasts message_updated. written is false (no error) for a missing
// row: updateMessageMetadata returns undefined and nothing is broadcast.
func (s *Service) UpdateMessageMetadata(ctx context.Context, id string, patch *jsonx.Object) (written bool, err error) {
	return s.UpdateMessageMetadataWith(ctx, id, func(any) (*jsonx.Object, error) { return patch, nil })
}

// UpdateMessageMetadataWith is UpdateMessageMetadata with the patch built
// from the stored metadata (getMessageById(id)?.metadata) in the same
// transaction, as Node's synchronous read-then-write is: build's error
// writes nothing and is returned.
func (s *Service) UpdateMessageMetadataWith(ctx context.Context, id string, build func(current any) (*jsonx.Object, error)) (written bool, err error) {
	return s.updateMessageMetadata(ctx, id, build, true)
}

// UpdateMessageMetadataQuiet is updateMessageMetadata alone, without the
// message_updated broadcast: skill extraction's analyzed stamp (G12).
func (s *Service) UpdateMessageMetadataQuiet(ctx context.Context, id string, patch *jsonx.Object) (written bool, err error) {
	return s.updateMessageMetadata(ctx, id, func(any) (*jsonx.Object, error) { return patch, nil }, false)
}

func (s *Service) updateMessageMetadata(ctx context.Context, id string, build func(current any) (*jsonx.Object, error), broadcast bool) (written bool, err error) {
	db, err := s.db()
	if err != nil || s.ThreadSync == nil {
		return false, errDefer
	}
	var buildErr error
	var out *jsonx.Object
	missing, user := false, false
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		if bad, err := surrogateCols(tx, []string{id}); err != nil || bad {
			return errDefer
		}
		row, err := messagesTable.One(tx, `WHERE "id" = ?`, id)
		if err != nil {
			return errDefer
		}
		if row == nil {
			missing = true
			return nil
		}
		// extractAndPersistImages runs for the broadcast only.
		if img, err := imageLike(row.Val("message")); broadcast && (err != nil || img) {
			return errDefer
		}
		meta, ok := spreadBase(row.Val("metadata"))
		if !ok {
			return errDefer
		}
		patch, err := build(row.Val("metadata"))
		if err != nil {
			buildErr = err
			return err
		}
		if patch == nil || patch.Has("usage") {
			return errDefer
		}
		for _, k := range patch.Keys() {
			meta.Set(k, patch.Val(k))
		}
		if u := meta.Val("usage"); jsonx.Truthy(u) {
			uo, ok := jsonx.AsObject(u)
			if !ok {
				return errDefer // {...usage} of a string or an array
			}
			meta.Set("usage", uo.Clone())
		}
		if _, err := tx.ExecContext(ctx, `UPDATE "chat_messages" SET "metadata" = ?, "updated_at" = ? WHERE "chat_messages"."id" = ?`,
			string(jsonx.Marshal(meta)), dbrow.Now(), id); err != nil {
			return err
		}
		out, user, err = rereadForBroadcast(tx, id)
		return err
	})
	if buildErr != nil {
		return false, buildErr
	}
	if err != nil {
		return false, errDefer
	}
	if missing {
		return false, nil
	}
	if user {
		if _, err := s.threadsRT(ctx, "time-clues", "messageId", id); err != nil {
			log.Printf("[after-turn] time clues for %s: Node did not answer: %v", id, err)
		}
	}
	if broadcast {
		s.broadcast(ctx, "message_updated", out)
	}
	return true, nil
}
