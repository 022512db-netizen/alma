package schema

import "fmt"

// defaultEmbeddingDimensions is memory-service.ts DEFAULT_EMBEDDING_DIMENSIONS.
const defaultEmbeddingDimensions = 1536

// createMemoryTables mirrors MemoryService.createTables (electron/memory-
// service.ts), which Node runs from DatabaseService.initialize's
// initializeMemoryAndEmbeddings, after createTables and
// ensureGalleryCacheReady (G18c). memory_embeddings is a vec0 table: Go's
// driver loads the sqlite-vec Node loads (internal/sqlitevec). Node's
// memoryService.initialize still runs it, a no-op on these tables. A failure
// disables memory in Node (initialize throws, caught); here it is logged and
// Node's run meets the same error.
func (m *migrator) createMemoryTables() {
	m.tryCatch(func() {
		m.must(`
            CREATE TABLE IF NOT EXISTS memories (
                id TEXT PRIMARY KEY,
                content TEXT NOT NULL,
                metadata TEXT NOT NULL,
                thread_id TEXT REFERENCES chat_threads(id) ON DELETE SET NULL,
                message_id TEXT,
                created_at TEXT NOT NULL,
                updated_at TEXT NOT NULL
            )
        `)
		m.must(fmt.Sprintf(`
            CREATE VIRTUAL TABLE IF NOT EXISTS memory_embeddings USING vec0(
                memory_id TEXT PRIMARY KEY,
                embedding FLOAT[%d]
            )
        `, defaultEmbeddingDimensions))
		m.must(`
            CREATE TABLE IF NOT EXISTS memory_metadata (
                key TEXT PRIMARY KEY,
                value TEXT NOT NULL
            )
        `)
		m.must(`
            CREATE TABLE IF NOT EXISTS memory_archive (
                id TEXT PRIMARY KEY,
                original_id TEXT NOT NULL,
                content TEXT NOT NULL,
                metadata TEXT NOT NULL,
                thread_id TEXT,
                message_id TEXT,
                user_id TEXT,
                original_created_at TEXT NOT NULL,
                original_updated_at TEXT NOT NULL,
                archived_at TEXT NOT NULL,
                archived_reason TEXT NOT NULL,
                archived_by TEXT NOT NULL,
                merged_into TEXT
            )
        `)
		m.must(`
            CREATE TABLE IF NOT EXISTS memory_sleep_runs (
                id TEXT PRIMARY KEY,
                started_at TEXT NOT NULL,
                ended_at TEXT,
                status TEXT NOT NULL,
                trigger TEXT NOT NULL,
                examined INTEGER NOT NULL DEFAULT 0,
                archived_exact INTEGER NOT NULL DEFAULT 0,
                archived_expired INTEGER NOT NULL DEFAULT 0,
                archived_orphan INTEGER NOT NULL DEFAULT 0,
                archived_similarity INTEGER NOT NULL DEFAULT 0,
                archived_llm INTEGER NOT NULL DEFAULT 0,
                input_tokens INTEGER NOT NULL DEFAULT 0,
                output_tokens INTEGER NOT NULL DEFAULT 0,
                error TEXT
            )
        `)
		for _, q := range []string{
			`CREATE INDEX IF NOT EXISTS idx_memories_thread_id ON memories(thread_id)`,
			`CREATE INDEX IF NOT EXISTS idx_memories_created_at ON memories(created_at)`,
			`CREATE INDEX IF NOT EXISTS idx_memories_updated_at ON memories(updated_at)`,
			`CREATE INDEX IF NOT EXISTS idx_memory_archive_archived_at ON memory_archive(archived_at DESC)`,
			`CREATE INDEX IF NOT EXISTS idx_memory_archive_archived_by ON memory_archive(archived_by)`,
			`CREATE INDEX IF NOT EXISTS idx_memory_archive_user_id ON memory_archive(user_id)`,
			`CREATE INDEX IF NOT EXISTS idx_memory_sleep_runs_started_at ON memory_sleep_runs(started_at DESC)`,
		} {
			m.must(q)
		}
		m.tryCatch(func() {
			if n, cols := m.columns("memory_sleep_runs"); n > 0 && !cols["input_tokens"] {
				m.must(`ALTER TABLE memory_sleep_runs ADD COLUMN input_tokens INTEGER NOT NULL DEFAULT 0`)
				m.must(`ALTER TABLE memory_sleep_runs ADD COLUMN output_tokens INTEGER NOT NULL DEFAULT 0`)
				m.log("memory_sleep_runs: added token columns")
			}
		}, func() { m.log("memory_sleep_runs migration failed") })
		m.tryCatch(func() {
			if _, cols := m.columns("memories"); !cols["user_id"] {
				m.must(`ALTER TABLE memories ADD COLUMN user_id TEXT`)
				m.must(`CREATE INDEX IF NOT EXISTS idx_memories_user_id ON memories(user_id)`)
				m.log("memories: added user_id")
			}
		}, func() { m.log("memories user_id migration failed") })
	}, func() { m.log("memory tables failed; Node's MemoryService meets the same error") })
}
