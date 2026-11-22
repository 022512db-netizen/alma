// Code mirrored from electron/references/{temporalIndex,timeClues,teamTimeClues}.ts
// (the *_MIGRATION template literals, verbatim). Keep in step with Node.

package schema

// TEMPORAL_INDEX_MIGRATION (electron/references/temporalIndex.ts)
const temporalIndexMigration = `
CREATE TABLE IF NOT EXISTS temporal_message_chunks (
    message_id TEXT NOT NULL, source_hash TEXT NOT NULL, chunk_offset INTEGER NOT NULL,
    text_length INTEGER NOT NULL, thread_id TEXT NOT NULL, facts TEXT NOT NULL,
    PRIMARY KEY(message_id, chunk_offset)
);
CREATE INDEX IF NOT EXISTS idx_temporal_chunks_thread ON temporal_message_chunks(thread_id);
CREATE TABLE IF NOT EXISTS temporal_fact_rows (
    id TEXT PRIMARY KEY, message_id TEXT NOT NULL, chunk_offset INTEGER NOT NULL,
    event_date TEXT, due_date TEXT, completed_date TEXT, fact TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_temporal_event ON temporal_fact_rows(event_date);
CREATE INDEX IF NOT EXISTS idx_temporal_due ON temporal_fact_rows(due_date);
CREATE INDEX IF NOT EXISTS idx_temporal_completed ON temporal_fact_rows(completed_date);
CREATE INDEX IF NOT EXISTS idx_temporal_message ON temporal_fact_rows(message_id, chunk_offset);
CREATE TRIGGER IF NOT EXISTS invalidate_temporal_message_update AFTER UPDATE OF message, created_at, metadata ON chat_messages
BEGIN DELETE FROM temporal_message_chunks WHERE message_id = NEW.id; DELETE FROM temporal_fact_rows WHERE message_id = NEW.id; END;
CREATE TRIGGER IF NOT EXISTS invalidate_temporal_message_delete AFTER DELETE ON chat_messages
BEGIN DELETE FROM temporal_message_chunks WHERE message_id = OLD.id; DELETE FROM temporal_fact_rows WHERE message_id = OLD.id; END;
`

// TIME_CLUES_MIGRATION (electron/references/timeClues.ts)
const timeCluesMigration = `
CREATE TABLE IF NOT EXISTS message_time_clues (
 id TEXT PRIMARY KEY, message_id TEXT NOT NULL, thread_id TEXT NOT NULL,
 date TEXT, clue TEXT NOT NULL, end_date TEXT, ignored INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_time_clues_date ON message_time_clues(date);
CREATE INDEX IF NOT EXISTS idx_time_clues_thread ON message_time_clues(thread_id);
CREATE INDEX IF NOT EXISTS idx_time_clues_message ON message_time_clues(message_id);
CREATE TABLE IF NOT EXISTS time_clue_seen (day TEXT NOT NULL, clue_id TEXT NOT NULL, PRIMARY KEY(day, clue_id));
CREATE TABLE IF NOT EXISTS time_clue_repairs (name TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS time_clue_index_state (message_id TEXT PRIMARY KEY, source_hash TEXT NOT NULL, parser TEXT NOT NULL);
CREATE TRIGGER IF NOT EXISTS invalidate_time_clues_update AFTER UPDATE OF message, created_at, metadata ON chat_messages
WHEN OLD.message IS NOT NEW.message OR OLD.created_at IS NOT NEW.created_at
 OR json_extract(OLD.metadata,'$.sentAtTimeZone') IS NOT json_extract(NEW.metadata,'$.sentAtTimeZone')
 OR json_extract(OLD.metadata,'$.source') IS NOT json_extract(NEW.metadata,'$.source')
 OR json_extract(OLD.metadata,'$.automated') IS NOT json_extract(NEW.metadata,'$.automated')
BEGIN DELETE FROM time_clue_seen WHERE clue_id IN (SELECT id FROM message_time_clues WHERE message_id=NEW.id);
DELETE FROM message_time_clues WHERE message_id=NEW.id; END;
CREATE TRIGGER IF NOT EXISTS invalidate_time_clues_delete AFTER DELETE ON chat_messages
BEGIN DELETE FROM time_clue_seen WHERE clue_id IN (SELECT id FROM message_time_clues WHERE message_id=OLD.id);
DELETE FROM message_time_clues WHERE message_id=OLD.id; END;
CREATE TRIGGER IF NOT EXISTS invalidate_time_clues_thread_delete AFTER DELETE ON chat_threads
BEGIN DELETE FROM time_clue_seen WHERE clue_id IN (SELECT id FROM message_time_clues WHERE thread_id=OLD.id);
DELETE FROM message_time_clues WHERE thread_id=OLD.id; END;
CREATE TRIGGER IF NOT EXISTS invalidate_time_clue_state_update AFTER UPDATE OF message, created_at, metadata ON chat_messages
BEGIN DELETE FROM time_clue_index_state WHERE message_id=NEW.id; END;
CREATE TRIGGER IF NOT EXISTS invalidate_time_clue_state_delete AFTER DELETE ON chat_messages
BEGIN DELETE FROM time_clue_index_state WHERE message_id=OLD.id; END;
CREATE TRIGGER IF NOT EXISTS invalidate_time_clue_state_thread_delete AFTER DELETE ON chat_threads
BEGIN DELETE FROM time_clue_index_state WHERE message_id IN (SELECT id FROM chat_messages WHERE thread_id=OLD.id); END;
`

// TEAM_TIME_CLUES_MIGRATION (electron/references/teamTimeClues.ts)
const teamTimeCluesMigration = `
CREATE TABLE IF NOT EXISTS team_time_clues (
 id TEXT PRIMARY KEY, message_id TEXT NOT NULL, thread_id TEXT NOT NULL, slot_id TEXT,
 channel_title TEXT NOT NULL, author TEXT NOT NULL, sent_at TEXT NOT NULL, time_zone TEXT,
 date TEXT, clue TEXT NOT NULL, end_date TEXT, ignored INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_team_time_clues_date ON team_time_clues(date);
CREATE INDEX IF NOT EXISTS idx_team_time_clues_message ON team_time_clues(message_id);
`
