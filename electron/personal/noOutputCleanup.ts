import { isNoOutputNotice } from '../../shared/lib/noOutputReply';

/** The slice of a SQLite handle this needs (better-sqlite3 and node:sqlite both fit). */
export interface CleanupDb {
    exec(sql: string): unknown;
    prepare(sql: string): {
        all(...params: unknown[]): unknown[];
        get(...params: unknown[]): unknown;
        run(...params: unknown[]): unknown;
    };
}

/**
 * Background runs used to post a bubble saying only "（无输出）" when they
 * had nothing to say (the sentinel was matched in English only). Remove
 * those notices: each is spliced out of its thread — its children
 * re-parented to its nearest kept ancestor and its id dropped from the
 * active path — in one transaction per thread, so no reader ever sees a
 * broken parent chain or an active path naming a missing row.
 * `onRemoved` cleans derived indexes (FTS, reference links) per message.
 */
export function removeNoOutputNotices(db: CleanupDb, onRemoved: (messageId: string) => void = () => {}): { removed: number; threads: number } {
    const rows = db
        .prepare(
            "SELECT id, thread_id, parent_id, message, metadata FROM chat_messages WHERE json_extract(metadata, '$.personal') IS NOT NULL AND length(message) < 4000"
        )
        .all() as { id: string; thread_id: string; parent_id: string | null; message: string; metadata: string | null }[];
    const byThread = new Map<string, { id: string; parentId: string | null }[]>();
    for (const row of rows) {
        let message: { role?: unknown; parts?: unknown } | null;
        let metadata: Record<string, unknown> | null;
        try {
            message = JSON.parse(row.message);
            metadata = row.metadata ? JSON.parse(row.metadata) : null;
        } catch {
            continue;
        }
        if (!isNoOutputNotice(message, metadata)) continue;
        const list = byThread.get(row.thread_id) ?? [];
        list.push({ id: row.id, parentId: row.parent_id });
        byThread.set(row.thread_id, list);
    }
    const reparent = db.prepare('UPDATE chat_messages SET parent_id = ? WHERE parent_id = ?');
    const remove = db.prepare('DELETE FROM chat_messages WHERE id = ?');
    const getThread = db.prepare('SELECT metadata FROM chat_threads WHERE id = ?');
    const setThread = db.prepare('UPDATE chat_threads SET metadata = ? WHERE id = ?');
    let removed = 0;
    for (const [threadId, notices] of byThread) {
        const ids = new Set(notices.map(n => n.id));
        const parentOf = new Map(notices.map(n => [n.id, n.parentId]));
        // A notice's parent may itself be a removed notice: walk up to a kept one.
        const keptParent = (id: string | null): string | null => {
            let cur = id;
            while (cur && ids.has(cur)) cur = parentOf.get(cur) ?? null;
            return cur;
        };
        db.exec('BEGIN');
        try {
            for (const n of notices) {
                reparent.run(keptParent(n.parentId), n.id);
                remove.run(n.id);
            }
            const thread = getThread.get(threadId) as { metadata: string | null } | undefined;
            let meta: Record<string, unknown> | null = null;
            try {
                meta = thread?.metadata ? JSON.parse(thread.metadata) : null;
            } catch {
                meta = null;
            }
            if (meta && Array.isArray(meta.activePath)) {
                meta.activePath = (meta.activePath as unknown[]).filter(id => typeof id !== 'string' || !ids.has(id));
                setThread.run(JSON.stringify(meta), threadId);
            }
            db.exec('COMMIT');
        } catch (err) {
            db.exec('ROLLBACK');
            throw err;
        }
        for (const n of notices) onRemoved(n.id);
        removed += notices.length;
    }
    return { removed, threads: byThread.size };
}
