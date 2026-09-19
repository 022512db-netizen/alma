import type { DatabaseService } from '../database-sqlite';

export type TimeClueParser = 'model' | 'grammar';

export interface TimeClueIndexResult {
    count: number;
    hasMore: boolean;
    /** Which reader produced the rows; 'grammar' is the offline fallback, null when nothing was read. */
    parser: TimeClueParser | null;
}

/**
 * What a message was last read with, so a second look at the same text (the
 * save path runs the index twice, a repair may run it again, a reconnect
 * re-delivers team posts) costs no model call. Keyed by message id for local
 * messages and `team:<post id>` for team posts; the chat_messages triggers
 * (see TIME_CLUES_MIGRATION) clear local keys with their rows.
 */
export function timeClueIndexState(db: DatabaseService, key: string): { sourceHash: string; parser: TimeClueParser } | null {
    const row = db.getSqlite()!.prepare('SELECT source_hash, parser FROM time_clue_index_state WHERE message_id=?').get(key) as
        | { source_hash: string; parser: TimeClueParser }
        | undefined;
    return row ? { sourceHash: row.source_hash, parser: row.parser } : null;
}

export function rememberTimeClueIndexState(db: DatabaseService, key: string, sourceHash: string, parser: TimeClueParser): void {
    db.getSqlite()!.prepare('INSERT OR REPLACE INTO time_clue_index_state(message_id,source_hash,parser) VALUES(?,?,?)').run(key, sourceHash, parser);
}
