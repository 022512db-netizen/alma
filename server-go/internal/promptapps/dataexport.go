package promptapps

import "database/sql"

// All is databaseService.getAllPromptApps(), for GET /api/data/export.
func All(db *sql.DB) ([]any, error) {
	return apps.All(db, `ORDER BY "sort_order" ASC, "created_at" DESC`)
}
