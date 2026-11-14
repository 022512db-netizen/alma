package threadshttp

import (
	"context"
	"database/sql"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// B50: the thread side of a project suggestion's accept (projects.ts
// acceptSuggestion), called from internal/threadbriefs.

// ThreadExists is !!databaseService.getThreadById(id). The row is read
// the way LinkWorkspace will read it, so a row Go cannot serialize defers
// before accept writes anything.
func (s *Service) ThreadExists(ctx context.Context, id string) (bool, error) {
	db, err := s.db()
	if err != nil {
		return false, err
	}
	row, err := threadsTable.One(db, `WHERE "id" = ?`, id)
	if err != nil {
		return false, err
	}
	return row != nil, nil
}

// LinkWorkspace is updateThread(id, { workspaceId }, { skipUpdatedAt: true })
// and the getThreadById that follows: the row to broadcast, nil when the
// thread is gone.
func (s *Service) LinkWorkspace(ctx context.Context, id, workspaceID string) (*jsonx.Object, error) {
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	upd := jsonx.NewObject()
	upd.Set("workspaceId", workspaceID)
	var row *jsonx.Object
	err = writeTx(ctx, db, func(tx *sql.Tx) (err error) {
		row, err = updateRow(tx, id, upd, true)
		return err
	})
	return row, err
}
