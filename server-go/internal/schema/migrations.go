package schema

import (
	"encoding/json"
	"strings"
	"unicode"
)

// The migrations createTables() calls, in electron/database-sqlite.ts
// order. A data step Go does not port exactly is left to Node (leave):
// it is not recorded, so Node's own createTables() runs it.

// createFtsTable mirrors createFtsTable (FTS_VERSION 6). The rebuild over
// existing messages is left to Node (its version stays unwritten, so Node
// drops, recreates and rebuilds); with no messages it is the DELETE.
func (m *migrator) createFtsTable() {
	const ftsVersion = 6
	m.tryCatch(func() {
		tableExists := len(m.strings(`SELECT name FROM sqlite_master WHERE type='table' AND name='messages_fts'`)) > 0
		needsRecreate := false
		if tableExists {
			m.must(`
                    CREATE TABLE IF NOT EXISTS fts_metadata (
                        key TEXT PRIMARY KEY,
                        value TEXT NOT NULL
                    )
                `)
			if m.ftsVersion() < 6 {
				needsRecreate = true
				m.must(`DROP TABLE IF EXISTS messages_fts`)
				m.log("Dropping old FTS table for recreation with jieba segmentation")
			}
		}
		isNewTable := !tableExists || needsRecreate
		m.must(`
                CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
                    message_id UNINDEXED,
                    thread_id UNINDEXED,
                    content
                )
            `)
		m.must(`
                CREATE TABLE IF NOT EXISTS fts_metadata (
                    key TEXT PRIMARY KEY,
                    value TEXT NOT NULL
                )
            `)
		currentVersion := m.ftsVersion()
		if isNewTable || currentVersion < ftsVersion {
			if m.count(`SELECT COUNT(*) as count FROM chat_messages`) > 0 {
				m.leave("rebuildFtsIndex")
				return
			}
			// rebuildFtsIndex over no messages.
			m.must(`DELETE FROM messages_fts`)
			m.must(`INSERT OR REPLACE INTO fts_metadata (key, value) VALUES ('version', ?)`, "6")
		}
	}, func() { m.log("Error creating FTS table") })
}

// ftsVersion is parseInt(fts_metadata.version, 10), 0 when missing.
func (m *migrator) ftsVersion() int {
	v := m.strings(`SELECT value FROM fts_metadata WHERE key = 'version'`)
	if len(v) == 0 {
		return 0
	}
	return jsParseInt(v[0])
}

// jsParseInt is parseInt(s, 10) for the comparisons here: NaN (no digits)
// reads 0, which compares as NaN does against 6 only for "<" — NaN < 6 is
// false in JS, so a NaN version is not "old". That is returned as 6.
func jsParseInt(s string) int {
	s = strings.TrimLeftFunc(s, jsSpace)
	neg := false
	if s != "" && (s[0] == '-' || s[0] == '+') {
		neg = s[0] == '-'
		s = s[1:]
	}
	n, digits := 0, 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
		digits++
		if n > 1<<30 {
			break
		}
	}
	if digits == 0 {
		return 6
	}
	if neg {
		return -n
	}
	return n
}

// jsSpace is the set String.prototype.trim strips.
func jsSpace(r rune) bool { return unicode.IsSpace(r) || r == 0xFEFF }

// migrateProvidersTableRemoveTypeConstraint mirrors Node: a probe insert
// with an unknown type; a CHECK failure rebuilds providers without it.
func (m *migrator) migrateProvidersTableRemoveTypeConstraint() {
	m.tryCatch(func() {
		m.must(`BEGIN`)
		err := m.run(func() {
			m.must(`
                INSERT INTO providers (id, name, type, api_key, models, enabled, created_at, updated_at)
                VALUES ('__type_constraint_test__', 'test', '__test_type__', '', '[]', 0, '', '')
            `)
			m.must(`DELETE FROM providers WHERE id = '__type_constraint_test__'`)
			m.must(`COMMIT`)
		})
		if err == nil {
			return
		}
		m.must(`ROLLBACK`)
		if !strings.Contains(err.Error(), errCheck.Error()) {
			panic(migErr{err})
		}
		m.log("Migrating providers table to remove type CHECK constraint...")
		m.must(`BEGIN TRANSACTION`)
		m.tryCatch(func() {
			m.must(`
                    CREATE TABLE providers_new (
                        id TEXT PRIMARY KEY,
                        name TEXT NOT NULL,
                        type TEXT NOT NULL,
                        api_key TEXT NOT NULL,
                        models TEXT NOT NULL,
                        base_url TEXT,
                        enabled BOOLEAN NOT NULL DEFAULT 1,
                        created_at TEXT NOT NULL,
                        updated_at TEXT NOT NULL
                    )
                `)
			m.must(`
                    INSERT INTO providers_new (id, name, type, api_key, models, base_url, enabled, created_at, updated_at)
                    SELECT id, name, type, api_key, models, base_url, enabled, created_at, updated_at FROM providers
                `)
			m.must(`DROP TABLE providers`)
			m.must(`ALTER TABLE providers_new RENAME TO providers`)
			m.must(`CREATE INDEX IF NOT EXISTS idx_providers_type ON providers(type)`)
			m.must(`CREATE INDEX IF NOT EXISTS idx_providers_enabled ON providers(enabled)`)
			m.must(`COMMIT`)
			m.log("Successfully removed type CHECK constraint from providers table")
		}, func() {
			m.must(`ROLLBACK`)
			panic(migErr{errCheck})
		})
	}, func() { m.log("Error during providers table migration to remove type constraint") })
}

const aihubmixOpenAIBaseURL = "https://api.inferera.com/v1"

// isLegacyAihubmixBaseURL is src/lib/aihubmix.ts's.
func isLegacyAihubmixBaseURL(baseURL string) bool {
	n := strings.TrimRight(strings.TrimFunc(baseURL, jsSpace), "/")
	return n == "" || n == "https://aihubmix.com" || n == "https://aihubmix.com/v1"
}

func (m *migrator) migrateAihubmixBackupDomain() {
	const name = "aihubmix_backup_domain_v1"
	if m.hasMigrationRun(name) {
		return
	}
	m.tryCatch(func() {
		rows, err := m.conn.QueryContext(m.ctx, `SELECT id, base_url FROM providers WHERE type = 'aihubmix'`)
		if err != nil {
			panic(migErr{err})
		}
		type cand struct{ id, baseURL string }
		var cands []cand
		for rows.Next() {
			var id string
			var base *string
			if err := rows.Scan(&id, &base); err != nil {
				rows.Close()
				panic(migErr{err})
			}
			c := cand{id: id}
			if base != nil {
				c.baseURL = *base
			}
			cands = append(cands, c)
		}
		rows.Close()
		for _, c := range cands {
			if isLegacyAihubmixBaseURL(c.baseURL) {
				m.must(`UPDATE providers SET base_url = ? WHERE id = ?`, aihubmixOpenAIBaseURL, c.id)
			}
		}
		m.markMigrationComplete(name)
	}, func() { m.log("Error migrating AiHubMix request domain") })
}

// migrateDuplicatePredefinedProviders: with at most one provider of each
// predefined type Node changes nothing and records the migration.
func (m *migrator) migrateDuplicatePredefinedProviders() {
	const name = "duplicate_predefined_providers_v1"
	if m.hasMigrationRun(name) {
		return
	}
	for _, typ := range []string{"openai", "anthropic", "google", "openrouter"} {
		if m.count(`SELECT COUNT(*) FROM providers WHERE type = ?`, typ) > 1 {
			m.leave(name)
			return
		}
	}
	m.markMigrationComplete(name)
}

// migrateProviderAvailableModels: the column, then Node's every-launch
// normalization of each provider's available_models. Go checks whether
// that normalization would change a row; if it might, it is left to Node.
func (m *migrator) migrateProviderAvailableModels() {
	m.try(func() {
		m.try(func() {
			m.must(`ALTER TABLE providers ADD COLUMN available_models TEXT NOT NULL DEFAULT '[]'`)
			m.log("Added available_models column to providers table")
		})
		rows, err := m.conn.QueryContext(m.ctx, `SELECT id, models, available_models FROM providers`)
		if err != nil {
			panic(migErr{err})
		}
		type prov struct{ id, models, avail string }
		var ps []prov
		for rows.Next() {
			var id string
			var models, avail *string
			if err := rows.Scan(&id, &models, &avail); err != nil {
				rows.Close()
				panic(migErr{err})
			}
			p := prov{id: id}
			if models != nil {
				p.models = *models
			}
			if avail != nil {
				p.avail = *avail
			}
			ps = append(ps, p)
		}
		rows.Close()
		for _, p := range ps {
			if !availableModelsSettled(p.models, p.avail) {
				m.leave("migrateProviderAvailableModels")
				return
			}
		}
	})
}

// availableModelsSettled reports a row Node's normalization leaves as it
// is: available_models is a non-empty array of objects with non-empty
// string ids, and it holds every enabled model (models: string ids or
// objects with an id). Anything else (an empty list, which Node may fill
// from provider_models_cache; JSON Go is unsure of) is not settled.
func availableModelsSettled(models, avail string) bool {
	if models == "" {
		models = "[]"
	}
	var av []map[string]any
	if json.Unmarshal([]byte(avail), &av) != nil || len(av) == 0 {
		return false
	}
	ids := map[string]bool{}
	for _, a := range av {
		id, ok := a["id"].(string)
		if !ok || id == "" {
			return false
		}
		ids[id] = true
	}
	var en []any
	if json.Unmarshal([]byte(models), &en) != nil {
		return false
	}
	for _, e := range en {
		var id string
		switch v := e.(type) {
		case string:
			id = v
		case map[string]any:
			id, _ = v["id"].(string)
		}
		if id != "" && !ids[id] {
			return false
		}
	}
	return true
}

// jsonDataMigration is a recorded migration over providers' JSON: with no
// providers Node only records it; otherwise it is left to Node.
func (m *migrator) jsonDataMigration(name, table string) {
	if m.hasMigrationRun(name) {
		return
	}
	if m.count(`SELECT COUNT(*) FROM `+table) > 0 {
		m.leave(name)
		return
	}
	m.markMigrationComplete(name)
}

func (m *migrator) migrateProviderModelsToIds() {
	m.tryCatch(func() { m.jsonDataMigration("provider_models_to_ids_v2", "providers") }, nil)
}

func (m *migrator) migrateCapabilitiesToCapabilityOverrides() {
	m.tryCatch(func() { m.jsonDataMigration("capabilities_to_capability_overrides_v1", "providers") }, nil)
}

func (m *migrator) migrateUnboundedImagenImageOutput() {
	m.tryCatch(func() { m.jsonDataMigration("unbounded_imagen_image_output_v1", "providers") }, nil)
}

// migrateRemoveNoOutputNotices (removeNoOutputNotices): nothing to splice
// without messages.
func (m *migrator) migrateRemoveNoOutputNotices() {
	m.tryCatch(func() { m.jsonDataMigration("remove_no_output_notices_v2", "chat_messages") }, nil)
}

func (m *migrator) migrateMCPOAuthTokensRemoveForeignKey() {
	const name = "mcp_oauth_tokens_remove_fk_v1"
	if m.hasMigrationRun(name) {
		return
	}
	m.tryCatch(func() {
		sqls := m.strings(`SELECT sql FROM sqlite_master WHERE type='table' AND name='mcp_oauth_tokens'`)
		if len(sqls) == 0 || !strings.Contains(sqls[0], "REFERENCES") {
			m.markMigrationComplete(name)
			return
		}
		m.log("Migrating mcp_oauth_tokens table to remove foreign key constraint...")
		m.must(`BEGIN TRANSACTION`)
		m.tryCatch(func() {
			m.must(`
                    CREATE TABLE mcp_oauth_tokens_new (
                        id TEXT PRIMARY KEY,
                        server_id TEXT NOT NULL,
                        authorization_server_url TEXT,
                        resource_url TEXT,
                        client_id TEXT,
                        client_secret TEXT,
                        client_id_issued_at INTEGER,
                        client_secret_expires_at INTEGER,
                        access_token TEXT,
                        refresh_token TEXT,
                        token_type TEXT,
                        expires_at INTEGER,
                        scope TEXT,
                        code_verifier TEXT,
                        last_refresh_at TEXT,
                        last_error_at TEXT,
                        last_error TEXT,
                        created_at TEXT NOT NULL,
                        updated_at TEXT NOT NULL
                    )
                `)
			m.must(`
                    INSERT INTO mcp_oauth_tokens_new
                    SELECT * FROM mcp_oauth_tokens
                `)
			m.must(`DROP TABLE mcp_oauth_tokens`)
			m.must(`ALTER TABLE mcp_oauth_tokens_new RENAME TO mcp_oauth_tokens`)
			m.must(`CREATE INDEX IF NOT EXISTS idx_mcp_oauth_tokens_server_id ON mcp_oauth_tokens(server_id)`)
			m.must(`COMMIT`)
			m.markMigrationComplete(name)
			m.log("Successfully removed foreign key constraint from mcp_oauth_tokens table")
		}, func() {
			m.must(`ROLLBACK`)
			panic(migErr{errCheck})
		})
	}, func() { m.log("Error during mcp_oauth_tokens foreign key migration") })
}

// galleryCandidates is rebuildGalleryImagesCache's candidate query: any
// message that can produce a gallery row.
func (m *migrator) galleryCandidates() bool {
	return len(m.strings(`SELECT m.id AS id
                 FROM chat_messages m INNER JOIN chat_threads t ON m.thread_id = t.id
                 WHERE (m.message LIKE '%"type":"file"%' OR m.message LIKE '%"image_base64"%') AND m.message LIKE '%"role":"assistant"%'
                 LIMIT 1`)) > 0
}

// rebuildGalleryImagesCache: with no candidate messages it is the DELETE.
// Otherwise the rebuild is Node's (syncGalleryImagesForMessage); the
// cache's schema_version is dropped so Node's ensureGalleryCacheReady
// rebuilds it even when createTables no longer sees a missing column.
func (m *migrator) rebuildGalleryImagesCache() {
	m.log("Rebuilding gallery_images cache...")
	if m.galleryCandidates() {
		m.leave("rebuildGalleryImagesCache")
		m.must(`DELETE FROM gallery_cache_meta WHERE key = 'schema_version'`)
		return
	}
	m.must(`BEGIN`)
	m.tryCatch(func() {
		m.must(`DELETE FROM gallery_images`)
		m.must(`COMMIT`)
	}, func() {
		m.must(`ROLLBACK`)
		panic(migErr{errCheck})
	})
}

// ensureGalleryCacheReady mirrors Node's (GALLERY_CACHE_SCHEMA_VERSION 2).
func (m *migrator) ensureGalleryCacheReady() {
	if len(m.strings(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'gallery_images'`)) == 0 {
		return
	}
	m.must(`CREATE TABLE IF NOT EXISTS gallery_cache_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
	version := m.strings(`SELECT value FROM gallery_cache_meta WHERE key = 'schema_version'`)
	probe := len(m.strings(`SELECT 1 FROM gallery_images LIMIT 1`)) > 0
	cleared := false
	m.try(func() {
		v := m.strings(`SELECT value FROM gallery_cache_meta WHERE key = 'cleared_before'`)
		cleared = len(v) > 0 && v[0] != ""
	})
	if (!probe && !cleared) || len(version) == 0 || version[0] != "2" {
		before := len(m.pending)
		m.rebuildGalleryImagesCache()
		if len(m.pending) > before {
			return
		}
		m.must(`INSERT OR REPLACE INTO gallery_cache_meta (key, value) VALUES ('schema_version', ?)`, "2")
	}
}
