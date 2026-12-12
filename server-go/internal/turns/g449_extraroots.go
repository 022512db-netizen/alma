package turns

import (
	"context"
	"database/sql"
	"encoding/json"
)

// bashExtraRoots is additionalPathsForWorkspacePath(cwd) for the Bash
// gate (bash.ts, G449): the additional folders of the project whose folder
// is root (a worktree without its own has its project's); nil when there
// are none or the lookup fails, as Node's catch gives [].
func (t *turn) bashExtraRoots(ctx context.Context, root string) []string {
	if root == "" || t.r.DB == nil {
		return nil
	}
	db := t.r.DB()
	if db == nil {
		return nil
	}
	var extra, parent sql.NullString
	var worktree sql.NullInt64
	if db.QueryRowContext(ctx, `SELECT "additional_paths", "is_worktree", "parent_workspace_id" FROM "workspaces" WHERE "path" = ? LIMIT 1`, root).
		Scan(&extra, &worktree, &parent) != nil {
		return nil
	}
	own := parseExtraRoots(extra.String)
	if len(own) > 0 || worktree.Int64 == 0 || parent.String == "" {
		return own
	}
	var pextra sql.NullString
	if db.QueryRowContext(ctx, `SELECT "additional_paths" FROM "workspaces" WHERE "id" = ?`, parent.String).Scan(&pextra) != nil {
		return nil
	}
	return parseExtraRoots(pextra.String)
}

// parseExtraRoots is parseAdditionalPaths (workspaces.ParseAdditionalPaths;
// that package imports this one): the strings of a JSON array, no empties,
// no repeats.
func parseExtraRoots(raw string) []string {
	if raw == "" {
		return nil
	}
	var v []any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, x := range v {
		if p, ok := x.(string); ok && p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}
