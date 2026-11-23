package teamhost

import (
	"context"
	"database/sql"
)

// EnsureTables is ensureTeamTables (electron/team/service.ts): the team
// ledger tables and their additive migrations. Node runs it at boot
// (team/core.ts); a lazy Go server that has not started Node runs it
// itself (G19) so the Go team routes read the same schema.
func EnsureTables(ctx context.Context, db *sql.DB) error {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS team_members (
            id TEXT PRIMARY KEY,
            name TEXT NOT NULL,
            avatar TEXT,
            role TEXT NOT NULL DEFAULT 'member',
            status TEXT NOT NULL DEFAULT 'active',
            token_hash TEXT,
            invited_at TEXT NOT NULL,
            joined_at TEXT,
            revoked_at TEXT,
            last_seen_at TEXT
        )`,
		`CREATE TABLE IF NOT EXISTS team_invites (
            code_hash TEXT PRIMARY KEY,
            name TEXT,
            created_at TEXT NOT NULL,
            expires_at TEXT NOT NULL,
            used_by TEXT,
            used_at TEXT
        )`,
		`CREATE TABLE IF NOT EXISTS team_channels (
            thread_id TEXT PRIMARY KEY,
            name TEXT NOT NULL,
            created_at TEXT NOT NULL
        )`,
		"?ALTER TABLE team_channels ADD COLUMN kind TEXT NOT NULL DEFAULT 'channel'",
		"?ALTER TABLE team_channels ADD COLUMN archived_at TEXT",
		`CREATE TABLE IF NOT EXISTS team_membership (
            id INTEGER PRIMARY KEY CHECK (id = 1),
            host_url TEXT NOT NULL,
            token TEXT NOT NULL,
            member_id TEXT NOT NULL,
            name TEXT NOT NULL,
            email TEXT NOT NULL DEFAULT '',
            avatar TEXT,
            team_name TEXT NOT NULL DEFAULT '',
            joined_at TEXT NOT NULL
        )`,
		`CREATE TABLE IF NOT EXISTS team_policy (
            id INTEGER PRIMARY KEY CHECK (id = 1),
            data TEXT NOT NULL,
            updated_at TEXT NOT NULL
        )`,
		"?ALTER TABLE team_members ADD COLUMN avatar TEXT",
		"?ALTER TABLE team_membership ADD COLUMN email TEXT NOT NULL DEFAULT ''",
		"?ALTER TABLE team_membership ADD COLUMN avatar TEXT",
		`CREATE TABLE IF NOT EXISTS team_audit (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            ts TEXT NOT NULL,
            actor TEXT NOT NULL,
            action TEXT NOT NULL,
            detail TEXT
        )`,
	} {
		tolerant := q[0] == '?' // try { … } catch { /* already there */ }
		if tolerant {
			q = q[1:]
		}
		if _, err := db.ExecContext(ctx, q); err != nil && !tolerant {
			return err
		}
	}
	return nil
}
