package schema

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgindex"
)

// The migrations createTables() calls, in electron/database-sqlite.ts
// order. A data step Go does not port exactly is left to Node (leave):
// it is not recorded, so Node's own createTables() runs it.

// createFtsTable mirrors createFtsTable (FTS_VERSION 6), the rebuild over
// existing messages included (G18c). A rebuild Go cannot do is left to
// Node (its version stays unwritten, so Node drops, recreates and
// rebuilds).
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
				_, _ = m.conn.ExecContext(m.ctx, `DELETE FROM fts_metadata WHERE key IN ('fts_map_v1', 'messages_fts_contentless')`)
				_, _ = m.conn.ExecContext(m.ctx, `DELETE FROM messages_fts_map`)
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
		needsRebuild := isNewTable || currentVersion < ftsVersion
		if needsRebuild {
			if !m.rebuildFtsIndex() {
				m.leave("rebuildFtsIndex")
				return
			}
			m.must(`INSERT OR REPLACE INTO fts_metadata (key, value) VALUES ('version', ?)`, "6")
		}
		// Once: startup-recovery injections indexed before msgindex.Text
		// kept them out leave the index (purgeRecoveryFromFts).
		if len(m.strings(`SELECT 1 FROM fts_metadata WHERE key = 'recovery_purged'`)) == 0 {
			if !needsRebuild {
				m.purgeRecoveryFromFts()
			}
			m.must(`INSERT OR REPLACE INTO fts_metadata (key, value) VALUES ('recovery_purged', '1')`)
		}
	}, func() { m.log("Error creating FTS table") })
}

// purgeRecoveryFromFts mirrors purgeRecoveryFromFts.
func (m *migrator) purgeRecoveryFromFts() {
	rows, err := m.conn.QueryContext(m.ctx, `SELECT id, message, metadata FROM chat_messages
                 WHERE metadata LIKE '%"source":"recovery"%' OR message LIKE '%[System: The app was restarted%'`)
	if err != nil {
		panic(migErr{err})
	}
	var drop []string
	for rows.Next() {
		var id, msg, meta sql.NullString
		if err := rows.Scan(&id, &msg, &meta); err != nil {
			rows.Close()
			panic(migErr{err})
		}
		mv, err := jsonx.Parse([]byte(msg.String))
		if err != nil {
			continue
		}
		var md any
		if meta.Valid && meta.String != "" {
			if md, err = jsonx.Parse([]byte(meta.String)); err != nil {
				continue
			}
		}
		if msgindex.IsRecoveryInjected(mv, md) {
			drop = append(drop, id.String)
		}
	}
	rows.Close()
	for _, id := range drop {
		if err := msgindex.DeleteFTS(m.ctx, m.conn, id); err != nil {
			panic(migErr{err})
		}
	}
	if len(drop) > 0 {
		m.log(fmt.Sprintf("removed %d startup-recovery message(s) from the search index", len(drop)))
	}
}

// errLeave aborts a step Go cannot do as Node would; its transaction is
// rolled back and the step left to Node.
var errLeave = errors.New("left to Node")

// rebuildFtsIndex mirrors rebuildFtsIndex (G18c): in one transaction the
// FTS rows are cleared and every message's text (extractTextFromMessageJson,
// tokenizeForIndex) inserted, in SELECT order. false, with nothing
// written, for a message Go cannot read as Node does (a lone surrogate
// escape; CJK text under the jieba kill switch). Any other failure is
// Node's logged error: rolled back, the version still written.
func (m *migrator) rebuildFtsIndex() bool {
	type idRow struct{ id, thread string }
	var ids []idRow
	rows, err := m.conn.QueryContext(m.ctx, `SELECT id, thread_id FROM chat_messages`)
	if err != nil {
		m.log("Error rebuilding FTS index")
		return true
	}
	for rows.Next() {
		var id, thread sql.NullString
		if err := rows.Scan(&id, &thread); err != nil {
			rows.Close()
			m.log("Error rebuilding FTS index")
			return true
		}
		ids = append(ids, idRow{id.String, thread.String})
	}
	rows.Close()
	m.must(`BEGIN`)
	leave := false
	err = m.run(func() {
		var clFlag string
		if m.conn.QueryRowContext(m.ctx, `SELECT value FROM fts_metadata WHERE key = 'messages_fts_contentless'`).Scan(&clFlag) == nil && clFlag == "1" {
			m.must(`DROP TABLE IF EXISTS messages_fts`)
			m.must(`CREATE VIRTUAL TABLE messages_fts USING fts5(message_id UNINDEXED, thread_id UNINDEXED, content)`)
			_, _ = m.conn.ExecContext(m.ctx, `DELETE FROM fts_metadata WHERE key = 'messages_fts_contentless'`)
		} else {
			m.must(`DELETE FROM messages_fts`)
		}
		_, _ = m.conn.ExecContext(m.ctx, `DELETE FROM fts_metadata WHERE key = 'fts_map_v1'`)
		_, _ = m.conn.ExecContext(m.ctx, `DELETE FROM messages_fts_map`)
		for _, r := range ids {
			var msg sql.NullString
			if err := m.conn.QueryRowContext(m.ctx, `SELECT message FROM chat_messages WHERE id = ?`, r.id).Scan(&msg); err != nil && !errors.Is(err, sql.ErrNoRows) {
				panic(migErr{err})
			}
			if msg.String == "" {
				continue
			}
			text, ok := msgindex.TextFromJSON(msg.String)
			if !ok {
				leave = true
				panic(migErr{errLeave})
			}
			if text == "" {
				continue
			}
			tok, ok := msgindex.Tokenize(text)
			if !ok {
				leave = true
				panic(migErr{errLeave})
			}
			m.must(`INSERT INTO messages_fts(message_id, thread_id, content) VALUES (?, ?, ?)`, r.id, r.thread, tok)
		}
		m.must(`COMMIT`)
	})
	if err != nil {
		m.must(`ROLLBACK`)
		if leave {
			return false
		}
		m.log("Error rebuilding FTS index")
	}
	return true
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

// isLegacyAihubmixBaseURL is shared/lib/aihubmix.ts's.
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

// migrateProviderAvailableModels mirrors Node (G18c): the column, then the
// every-launch normalization of each provider's available_models. A row
// Go cannot read as Node does (a lone surrogate escape; available_models
// JSON that is not an array) leaves the step to Node, with nothing written.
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
		type prov struct {
			id            string
			models, avail string
		}
		var ps []prov
		for rows.Next() {
			var id, models, avail sql.NullString
			if err := rows.Scan(&id, &models, &avail); err != nil {
				rows.Close()
				panic(migErr{err})
			}
			ps = append(ps, prov{id.String, models.String, avail.String})
		}
		rows.Close()
		type write struct{ id, value string }
		var writes []write
		for _, p := range ps {
			cache := func() (string, bool, error) {
				var v sql.NullString
				err := m.conn.QueryRowContext(m.ctx, `SELECT models FROM provider_models_cache WHERE provider_id = ? ORDER BY fetched_at DESC LIMIT 1`, p.id).Scan(&v)
				if errors.Is(err, sql.ErrNoRows) {
					return "", false, nil
				}
				return v.String, err == nil, err
			}
			value, update, leave := normalizeAvailableModels(p.models, p.avail, cache)
			if leave {
				m.leave("migrateProviderAvailableModels")
				return
			}
			if update {
				writes = append(writes, write{p.id, value})
			}
		}
		for _, w := range writes {
			m.tryCatch(func() {
				m.must(`UPDATE providers SET available_models = ? WHERE id = ?`, w.value, w.id)
			}, func() { m.log("Error migrating available_models for provider " + w.id) })
		}
	})
}

// normalizeAvailableModels is one provider's pass of Node's
// migrateProviderAvailableModels: the available_models JSON to write and
// whether to write it. leave: Go cannot tell what Node would do. A
// provider Node's try/catch skips (cache JSON whose .map throws, a cache
// query that fails) is update=false, as Node writes nothing for it.
func normalizeAvailableModels(models, avail string, cache func() (string, bool, error)) (value string, update, leave bool) {
	if avail == "" {
		avail = "[]"
	}
	if models == "" {
		models = "[]"
	}
	if hasSurrogateEscape(avail) || hasSurrogateEscape(models) {
		return "", false, true
	}
	var cur []any
	if v, err := jsonx.Parse([]byte(avail)); err == nil {
		arr, isArr := v.([]any)
		if !isArr {
			return "", false, true
		}
		cur = arr
	}
	// enabled models: ids, or (rows from before provider_models_to_ids) objects.
	var enabled []*jsonx.Object
	if v, err := jsonx.Parse([]byte(models)); err == nil {
		arr, _ := v.([]any)
		for _, e := range arr {
			var o *jsonx.Object
			switch x := e.(type) {
			case string:
				o = jsonx.NewObject()
				o.Append("id", x)
			case *jsonx.Object:
				o = x
			}
			if o == nil {
				continue
			}
			if id, isStr := o.Val("id").(string); isStr && id != "" {
				enabled = append(enabled, o)
			}
		}
	}
	manual := func(e *jsonx.Object) *jsonx.Object {
		id := e.Val("id").(string)
		o := jsonx.NewObject()
		o.Append("id", id)
		if name := e.Val("name"); jsonx.Truthy(name) {
			o.Append("name", name)
		} else {
			o.Append("name", id)
		}
		if c := e.Val("capabilities"); jsonx.Truthy(c) {
			o.Append("capabilityOverrides", c)
		} else if c, has := e.Get("capabilityOverrides"); has {
			o.Append("capabilityOverrides", c)
		}
		o.Append("isManual", true)
		return o
	}
	if len(cur) > 0 {
		valid := make([]any, 0, len(cur))
		ids := map[string]bool{}
		for _, a := range cur {
			o, isObj := jsonx.AsObject(a)
			if !isObj {
				continue
			}
			if id, isStr := o.Val("id").(string); isStr && id != "" {
				valid = append(valid, a)
				ids[id] = true
			}
		}
		updated := len(valid) != len(cur)
		for _, e := range enabled {
			if !ids[e.Val("id").(string)] {
				valid = append(valid, manual(e))
				updated = true
			}
		}
		if !updated {
			return "", false, false
		}
		return jsonx.MarshalString(valid), true, false
	}
	var migrated []any
	raw, found, err := cache()
	if err != nil {
		return "", false, false
	}
	if found {
		if raw == "" {
			raw = "[]"
		}
		if hasSurrogateEscape(raw) {
			return "", false, true
		}
		if v, err := jsonx.Parse([]byte(raw)); err == nil {
			arr, isArr := v.([]any)
			if !isArr {
				return "", false, false // migratedModels.map is not a function
			}
			migrated = arr
		} else {
			migrated = []any{}
		}
	}
	ids := map[string]bool{}
	for _, c := range migrated {
		if c == nil {
			return "", false, false // m.id of null throws
		}
		if o, isObj := jsonx.AsObject(c); isObj {
			if id, isStr := o.Val("id").(string); isStr {
				ids[id] = true
			}
		}
	}
	for _, e := range enabled {
		if !ids[e.Val("id").(string)] {
			migrated = append(migrated, manual(e))
		}
	}
	if len(migrated) == 0 {
		return "", false, false
	}
	return jsonx.MarshalString(migrated), true, false
}

// hasSurrogateEscape: a lone surrogate escape, which JSON.parse keeps and
// Go's decoder turns into U+FFFD (Go does not guess; Node runs the step).
func hasSurrogateEscape(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, `\ud8`) || strings.Contains(s, `\ud9`) || strings.Contains(s, `\uda`) || strings.Contains(s, `\udb`) ||
		strings.Contains(s, `\udc`) || strings.Contains(s, `\udd`) || strings.Contains(s, `\ude`) || strings.Contains(s, `\udf`)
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

// migrateRemoveNoOutputNotices mirrors migrateRemoveNoOutputNotices (G444,
// was left to Node whenever there were messages): the "（无输出）"
// notices are spliced out (g444_nooutput.go).
func (m *migrator) migrateRemoveNoOutputNotices() {
	const name = "remove_no_output_notices_v2"
	if m.hasMigrationRun(name) {
		return
	}
	m.tryCatch(func() {
		removed, threads, ok := m.removeNoOutputNotices()
		if !ok {
			m.leave(name)
			return
		}
		if removed > 0 {
			m.log(fmt.Sprintf(`Removed %d empty "(no output)" notice(s) from %d thread(s)`, removed, threads))
		}
		m.markMigrationComplete(name)
	}, func() { m.log("Error removing no-output notices") })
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

// galleryImages reports whether rebuildGalleryImagesCache's candidates
// (any message that can produce a gallery row) might produce one: an
// assistant message with an image file part or a tool part carrying an
// image (extractToolPartImage, read generously). Candidates that cannot
// (a PDF file part, say) make the rebuild the DELETE alone, as in Node.
func (m *migrator) galleryImages() bool {
	ids := m.strings(`SELECT m.id AS id
                 FROM chat_messages m INNER JOIN chat_threads t ON m.thread_id = t.id
                 WHERE (m.message LIKE '%"type":"file"%' OR m.message LIKE '%"image_base64"%') AND m.message LIKE '%"role":"assistant"%'`)
	for _, id := range ids {
		var raw sql.NullString
		if err := m.conn.QueryRowContext(m.ctx, `SELECT message FROM chat_messages WHERE id = ?`, id).Scan(&raw); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			panic(migErr{err})
		}
		if raw.String == "" {
			continue
		}
		if hasSurrogateEscape(raw.String) {
			return true
		}
		v, err := jsonx.Parse([]byte(raw.String))
		if err != nil {
			continue // JSON.parse throws: skipped
		}
		msg, isObj := jsonx.AsObject(v)
		if !isObj || msg.Val("role") != "assistant" {
			continue
		}
		parts, _ := msg.Val("parts").([]any)
		for _, pv := range parts {
			part, isObj := jsonx.AsObject(pv)
			if !isObj {
				continue
			}
			typ, _ := part.Val("type").(string)
			if mt, isStr := part.Val("mediaType").(string); typ == "file" && isStr && strings.Contains(mt, "image") {
				return true
			}
			if !strings.HasPrefix(typ, "tool-") && typ != "dynamic-tool" {
				continue
			}
			out, isObj := jsonx.AsObject(part.Val("output"))
			if !isObj {
				continue
			}
			if _, isStr := out.Val("image_base64").(string); isStr {
				return true
			}
			if _, isStr := out.Val("image_cache_file").(string); isStr {
				return true
			}
		}
	}
	return false
}

// rebuildGalleryImagesCache: with no candidate that can produce a row it
// is the DELETE. Otherwise the rebuild is Node's (syncGalleryImagesForMessage
// decodes the images); the cache's schema_version is dropped so Node's
// ensureGalleryCacheReady rebuilds it even when createTables no longer
// sees a missing column.
func (m *migrator) rebuildGalleryImagesCache() {
	m.log("Rebuilding gallery_images cache...")
	if m.galleryImages() {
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
