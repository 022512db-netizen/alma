package schema

import (
	"context"
	"database/sql"
)

// OldFixture turns a migrated database into an older shape: a few
// columns that createTables() (and MemoryService.createTables) adds with
// ALTER TABLE are dropped, the FTS
// version and the AiHubMix migration are forgotten, and an AiHubMix
// provider on the legacy domain is added, and auto_vacuum is
// NONE, as on profiles from before it. Migrating it again must add the
// columns back and redo those steps, in Go as in Node.
func OldFixture(ctx context.Context, db *sql.DB) error {
	for _, q := range []string{
		`ALTER TABLE providers DROP COLUMN api_format`,
		`ALTER TABLE providers DROP COLUMN custom_headers`,
		`ALTER TABLE workspaces DROP COLUMN icon`,
		`ALTER TABLE workspaces DROP COLUMN additional_paths`,
		`ALTER TABLE email_accounts DROP COLUMN notify`,
		`ALTER TABLE gallery_images DROP COLUMN file_path`,
		`ALTER TABLE chat_threads DROP COLUMN fast_mode`,
		// memory tables from before user_id and the sleep runs' tokens (G18c)
		`DROP INDEX idx_memories_user_id`,
		`ALTER TABLE memories DROP COLUMN user_id`,
		`ALTER TABLE memory_sleep_runs DROP COLUMN input_tokens`,
		`ALTER TABLE memory_sleep_runs DROP COLUMN output_tokens`,
		`DELETE FROM fts_metadata WHERE key = 'version'`,
		`DELETE FROM migrations WHERE name = 'aihubmix_backup_domain_v1'`,
		`INSERT INTO providers (id, name, type, api_key, models, available_models, enabled, created_at, updated_at, base_url)
		 VALUES ('aihubmix', 'AiHubMix', 'aihubmix', '', '["m1"]', '[{"id":"m1","name":"m1"}]', 1, '', '', 'https://aihubmix.com/')`,
		// a profile from before incremental auto-vacuum
		`PRAGMA auto_vacuum = NONE`,
		`VACUUM`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}
