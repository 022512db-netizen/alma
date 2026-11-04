import { createRequire } from 'module';
import { describe, expect, it } from 'vitest';
import { removeNoOutputNotices, type CleanupDb } from './noOutputCleanup';

// node:sqlite (Node 22+) stands in for better-sqlite3, which is built for Electron.
const { DatabaseSync } = createRequire(import.meta.url)('node:sqlite') as { DatabaseSync: new (path: string) => CleanupDb & { close(): void } };

function seed() {
    const db = new DatabaseSync(':memory:');
    db.exec(`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, metadata TEXT DEFAULT '{}');
             CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, parent_id TEXT, message TEXT NOT NULL, metadata TEXT DEFAULT '{}');`);
    const add = (id: string, parent: string | null, role: string, text: string, metadata: Record<string, unknown> = {}) =>
        db
            .prepare('INSERT INTO chat_messages (id, thread_id, parent_id, message, metadata) VALUES (?, ?, ?, ?, ?)')
            .run(id, 't', parent, JSON.stringify({ id, role, parts: [{ type: 'text', text }] }), JSON.stringify(metadata));
    const personal = { personal: { type: 'message', runId: 'r', status: 'done', title: 'herdr · alma' } };
    add('u1', null, 'user', 'hi');
    add('a1', 'u1', 'assistant', 'hello');
    add('n1', 'a1', 'assistant', '（无输出）', personal);
    add('n2', 'n1', 'assistant', '磁盘已满，我先清理空间。 (no output)', { personal: { type: 'routine', jobId: 'j' } });
    add('r1', 'n2', 'assistant', 'Three things happened today.', personal);
    // The model's own streamed reply is not a notice: kept even if it says (no output).
    add('a2', 'r1', 'assistant', '(no output)');
    add('u2', 'a2', 'user', '好烦啊');
    db.prepare('INSERT INTO chat_threads (id, metadata) VALUES (?, ?)').run(
        't',
        JSON.stringify({ activePath: ['u1', 'a1', 'n1', 'n2', 'r1', 'a2', 'u2'], pinned: true })
    );
    return db;
}

describe('removeNoOutputNotices', () => {
    it('splices empty notices out of the chain and the active path, keeping everything else', () => {
        const db = seed();
        const cleaned: string[] = [];
        expect(removeNoOutputNotices(db, id => cleaned.push(id))).toEqual({ removed: 2, threads: 1 });
        expect(cleaned.sort()).toEqual(['n1', 'n2']);
        const rows = db.prepare('SELECT id, parent_id FROM chat_messages ORDER BY rowid').all() as { id: string; parent_id: string | null }[];
        expect(rows).toEqual([
            { id: 'u1', parent_id: null },
            { id: 'a1', parent_id: 'u1' },
            { id: 'r1', parent_id: 'a1' },
            { id: 'a2', parent_id: 'r1' },
            { id: 'u2', parent_id: 'a2' },
        ]);
        const meta = JSON.parse((db.prepare('SELECT metadata FROM chat_threads WHERE id = ?').get('t') as { metadata: string }).metadata);
        expect(meta).toEqual({ activePath: ['u1', 'a1', 'r1', 'a2', 'u2'], pinned: true });
        // Running again finds nothing.
        expect(removeNoOutputNotices(db)).toEqual({ removed: 0, threads: 0 });
        db.close();
    });
});
