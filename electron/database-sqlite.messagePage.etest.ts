import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { DatabaseService } from './database-sqlite';
let db: DatabaseService;
beforeEach(async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-message-page-etest-'));
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = path.join(dir, 'test.db');
    await db.initialize();
});
afterEach(() => db.close());
describe('bounded original message pages in real SQLite', () => {
    it('pages the selected branch in active order without including another version', () => {
        const thread = db.createThread('TIME-CROSS-02');
        const add = (id: string, text: string, append = true) =>
            db.addMessage(thread.id, { id, role: 'user', parts: [{ type: 'text', text }] }, { appendToActivePath: append })[0];
        const a = add('a', 'test prefix'.repeat(20) + '\nactual work at the end');
        const b = add('b', 'second original');
        add('other-version', 'not selected', false);
        db.updateThread(thread.id, { metadata: { activePath: [b.id, a.id] } });
        const first = db.getMessagePageByThreadId(thread.id, 0, 1);
        expect(first.scope).toBe('active-path');
        expect(first.total).toBe(2);
        expect(first.messages.map(m => m.id)).toEqual([b.id]);
        expect(db.getMessagePageByThreadId(thread.id, 1, 1).messages[0].message.parts).toEqual(a.message.parts);
        expect(db.getMessagePageByThreadId(thread.id, 2, 1).messages).toEqual([]);
    });
    it('discloses missing rows instead of silently asserting full coverage', () => {
        const thread = db.createThread('missing');
        db.getSqlite()!
            .prepare('UPDATE chat_threads SET metadata = ? WHERE id = ?')
            .run(JSON.stringify({ activePath: ['missing-id'] }), thread.id);
        expect(db.getMessagePageByThreadId(thread.id, 0, 1)).toMatchObject({ total: 1, messages: [], missingMessageIds: ['missing-id'] });
        expect(db.getThreadById(thread.id)?.metadata?.activePath).toEqual(['missing-id']);
    });
    it('date discovery returns source IDs but never calls message-time completion-time', () => {
        const thread = db.createThread('time source');
        db.addMessage(thread.id, { id: 'one', role: 'user', parts: [{ type: 'text', text: 'older event imported now' }] });
        const rows = db.getThreadsInMessageTimeRange('2000-01-01T00:00:00Z', '2100-01-01T00:00:00Z');
        expect(rows.map(r => r.id)).toEqual([thread.id]);
        const plan = db
            .getSqlite()!
            .prepare(
                `EXPLAIN QUERY PLAN SELECT thread_id, id FROM chat_messages
            WHERE created_at >= ? AND created_at < ? AND parent_tool_call_id IS NULL`
            )
            .all('2000', '2100') as Array<{ detail: string }>;
        expect(plan.some(row => row.detail.includes('COVERING INDEX idx_messages_sent_time_sources'))).toBe(true);
    });
});
