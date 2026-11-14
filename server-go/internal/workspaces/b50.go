package workspaces

import (
	"context"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// B50: the workspace writes of a project suggestion's accept
// (projects.ts acceptSuggestion), called from internal/threadbriefs.

// ProjectAt is acceptSuggestion's project lookup: the first workspace of
// getAllWorkspaces({ includeHiddenTemporary, includeWorktrees }) (newest
// first, archived left out) whose path is location, else
// createWorkspace({ path: location, name }). It returns the id.
func (s *Service) ProjectAt(ctx context.Context, location, name string) (string, error) {
	db := s.db()
	if db == nil {
		return "", errDefer
	}
	ws, err := queryOne(ctx, db, `"archived_at" IS NULL AND "path" = ? ORDER BY "created_at" DESC`, location)
	if err != nil {
		return "", err
	}
	if ws != nil {
		return ws.ID(), nil
	}
	now := nowISO()
	ws, err = insertWorkspace(ctx, db, newWorkspace{path: location, name: name, showInList: true, createdAt: now, updatedAt: now})
	if err != nil {
		return "", err
	}
	return ws.ID(), nil
}

// ConfirmCard is updateWorkspace(id, { projectCard: card, name }). A
// workspace that is not there defers (Node would go on to link threads to
// it).
func (s *Service) ConfirmCard(ctx context.Context, id, card, name string) error {
	db := s.db()
	if db == nil {
		return errDefer
	}
	ws, err := updateRow(ctx, db, id, []string{"project_card", "name"}, []any{card, name})
	if err != nil {
		return err
	}
	if ws == nil {
		return httpx.ErrDefer
	}
	return nil
}
