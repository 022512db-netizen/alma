package workspaces

import (
	"context"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// EffectivePins is databaseService.getWorkspacePinnedReferences(id) for
// another package (the turn's referenced-objects block): [{uri, label}].
func EffectivePins(ctx context.Context, db querier, id string) ([]any, error) {
	return effectivePins(ctx, db, id)
}

// RowByID is databaseService.getWorkspaceById(id) as drizzle returns it;
// nil when absent.
func RowByID(ctx context.Context, db querier, id string) (*jsonx.Object, error) {
	ws, err := byID(ctx, db, id)
	if err != nil || ws == nil {
		return nil, err
	}
	return ws.obj, nil
}
