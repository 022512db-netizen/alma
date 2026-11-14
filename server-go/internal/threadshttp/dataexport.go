package threadshttp

import "database/sql"

// AllThreads is databaseService.getAllThreads() (every row but prompt-app
// threads, in the sidebar's order), for GET /api/data/export.
func AllThreads(db *sql.DB) ([]any, error) {
	return threadsTable.All(db, listOrder)
}

// ThreadMessages is databaseService.getMessagesByThreadId(id): every stored
// row of the thread, by timestamp.
func ThreadMessages(db *sql.DB, threadID string) ([]any, error) {
	return messagesTable.All(db, `WHERE "thread_id" = ? ORDER BY "timestamp" ASC`, threadID)
}
