package customthemes

import "database/sql"

// All is databaseService.getAllCustomThemes(), for GET /api/data/export.
func All(db *sql.DB) ([]any, error) {
	return table.All(db, `ORDER BY "created_at" DESC`)
}
