package memories

import "database/sql"

// All is memoryService.getAllMemories({}) (the 100 most recently updated),
// for GET /api/data/export.
func All(db *sql.DB) ([]any, error) {
	return allMemories(db, "", 0, 0)
}
