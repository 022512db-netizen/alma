package threadshttp

import (
	"context"
	"database/sql"
	"math"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// RememberFixedOverhead is the store half of server.ts rememberFixedOverhead
// (G4c): thread.metadata.fixedOverheadTokens = tokens, written through
// updateThread(…, {skipUpdatedAt: true}) when the stored value is not a
// number or differs by more than max(200, 5%). A missing thread is a no-op.
// An error (httpx.ErrDefer included) means nothing was written.
func (s *Service) RememberFixedOverhead(ctx context.Context, threadID string, tokens float64) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	return writeTx(ctx, db, func(tx *sql.Tx) error {
		t, err := threadsTable.One(tx, `WHERE "id" = ?`, threadID)
		if err != nil || t == nil {
			return err
		}
		if !overheadMoved(t.Val("metadata"), tokens) {
			return nil
		}
		meta := jsonx.NewObject()
		meta.Set("fixedOverheadTokens", tokens)
		updates := jsonx.NewObject()
		updates.Set("metadata", meta)
		_, err = updateRow(tx, threadID, updates, true)
		return err
	})
}

// overheadMoved is rememberFixedOverhead's check on the stored value.
func overheadMoved(metadata any, tokens float64) bool {
	m, ok := jsonx.AsObject(metadata)
	if !ok {
		return true
	}
	stored, ok := m.Val("fixedOverheadTokens").(float64)
	return !ok || math.Abs(stored-tokens) > math.Max(200, tokens*0.05)
}
