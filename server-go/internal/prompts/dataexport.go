package prompts

import "database/sql"

// All is databaseService.getAllPrompts(), for GET /api/data/export.
func All(db *sql.DB) ([]any, error) {
	return table.All(db, `ORDER BY "sort_order" ASC, "created_at" DESC`)
}
