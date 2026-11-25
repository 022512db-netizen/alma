package threadshttp

// Recently Deleted (thread_trash): a thread Go deletes is first copied,
// rows as stored, into thread_trash in the same transaction — Node's
// databaseService.deleteThread → snapshotThreadToTrash. Listing, restoring
// and purging the entries stay Node's routes (/api/trash/threads…, proxied).
// A trashed chat keeps its folder: deleteThreadRows hands back no
// workspace, so neither Go nor Node's `deleted` half trashes it until the
// entry is purged.

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/yetone/alma/server-go/internal/dbrow"
)

// threadTrashTables is THREAD_TRASH_TABLES (electron/database-sqlite.ts):
// the tables whose thread_id rows go to the trash with the thread.
var threadTrashTables = []string{"chat_messages", "turn_contexts", "reference_links", "reference_snippets", "usage_records"}

// rawRows reads a query's rows as column → value maps (TEXT as string).
func rawRows(ctx context.Context, tx dbtx, query string, args ...any) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				m[c] = string(b)
			} else {
				m[c] = vals[i]
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// trashThread is snapshotThreadToTrash for the chat_threads row `row`;
// false = not trashed (an incognito chat is deleted for good).
func trashThread(ctx context.Context, tx dbtx, row map[string]any) (bool, error) {
	if n, ok := row["is_incognito"].(int64); ok && n != 0 {
		return false, nil
	}
	id, _ := row["id"].(string)
	tables := map[string]any{"chat_threads": []map[string]any{row}}
	count := 0
	for _, t := range threadTrashTables {
		rows, err := rawRows(ctx, tx, `SELECT * FROM `+t+` WHERE thread_id = ?`, id)
		if err != nil {
			rows = []map[string]any{} // Node's catch: a table this profile lacks
		}
		tables[t] = rows
		if t == "chat_messages" {
			for _, m := range rows {
				if p, _ := m["parent_tool_call_id"].(string); p == "" {
					count++
				}
			}
		}
	}
	payload, err := json.Marshal(map[string]any{"version": 1, "tables": tables})
	if err != nil {
		return false, err
	}
	str := func(k string) any {
		if s, ok := row[k].(string); ok {
			return s
		}
		return nil
	}
	title, _ := row["title"].(string)
	_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO thread_trash (thread_id, title, workspace_id, artifact_workspace_id, message_count, deleted_at, payload) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, title, str("workspace_id"), str("artifact_workspace_id"), count, dbrow.Now(), string(payload))
	if err != nil {
		return false, err
	}
	return true, nil
}

// trashedThreadUses reports whether a Recently Deleted chat still owns the
// workspace (orphanedChatWorkspace's thread_trash check).
func trashedThreadUses(ctx context.Context, db *sql.DB, workspaceID string) bool {
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM thread_trash WHERE workspace_id = ? OR artifact_workspace_id = ? LIMIT 1`, workspaceID, workspaceID).Scan(&one)
	return err == nil
}
