package workspaces

import (
	"context"
	"database/sql"
)

// AllForExport is databaseService.getAllWorkspaces({ includeHiddenTemporary:
// true }) (no worktrees, no archived projects), for GET /api/data/export.
func AllForExport(ctx context.Context, db *sql.DB) ([]any, error) {
	list, err := queryAll(ctx, db, ` WHERE ("is_worktree" = 0 OR "is_worktree" IS NULL) AND "archived_at" IS NULL ORDER BY "created_at" DESC`)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(list))
	for i, w := range list {
		out[i] = w.obj
	}
	return out, nil
}
