import { describe, expect, it } from 'vitest';
import { SendDedupe, sendOptimisticId } from './send-dedupe';

describe('sendOptimisticId', () => {
    const user = { role: 'user', parts: [] };
    it('is the id of a plain new message', () => {
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: { optimisticId: 'optimistic-1795488528634' } })).toBe('optimistic-1795488528634');
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: { optimisticId: ' o1 ' } })).toBe('o1');
    });
    it('is null for retries, edits, regenerates and frames with no id', () => {
        const meta = { optimisticId: 'o1' };
        expect(sendOptimisticId({ userMessage: user })).toBeNull();
        expect(sendOptimisticId({ userMessageMetadata: meta })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: meta, retryOfMessageId: 'm1' })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: meta, replaceMessageId: 'm1' })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: meta, regenerate: true })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: { optimisticId: 7 } })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: { optimisticId: '  ' } })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: { optimisticId: 'x'.repeat(201) } })).toBeNull();
    });
});

describe('SendDedupe', () => {
    it('takes a send once per thread, until forgotten or past the TTL', () => {
        let now = 1000;
        const d = new SendDedupe(60_000, () => now);
        expect(d.has('t1', 'o1')).toBe(false);
        d.take('t1', 'o1');
        expect(d.has('t1', 'o1')).toBe(true);
        expect(d.has('t2', 'o1')).toBe(false); // per thread
        d.forget('t1', 'o1');
        expect(d.has('t1', 'o1')).toBe(false);
        d.take('t1', 'o1');
        now += 60_001;
        expect(d.has('t1', 'o1')).toBe(false);
    });
    it('stays bounded', () => {
        const d = new SendDedupe();
        for (let i = 0; i < 6000; i++) d.take('t', `o${i}`);
        expect(d.has('t', 'o5999')).toBe(true);
        expect(d.has('t', 'o0')).toBe(false);
    });
});

describe('OPTIMISTIC_ROW_SQL', () => {
    // node:sqlite, as the database's own chat_messages columns this query reads.
    it("finds an earlier send's row, never the row this send wrote (Go's entry)", async () => {
        const { DatabaseSync } = await import('node:sqlite');
        const { OPTIMISTIC_ROW_SQL } = await import('./send-dedupe');
        const db = new DatabaseSync(':memory:');
        db.exec('CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT, timestamp TEXT, metadata TEXT)');
        const add = db.prepare('INSERT INTO chat_messages VALUES (?, ?, ?, ?)');
        add.run('t1-user-1', 't1', '2026-12-02T02:15:49.000Z', JSON.stringify({ optimisticId: 'optimistic-1', sentAtTimeZone: 'Asia/Shanghai' }));
        const q = db.prepare(OPTIMISTIC_ROW_SQL);
        const since = '2026-12-02T01:45:49.000Z';
        // The send Go entered: its own row is no repeat, so the turn runs.
        expect(q.get('t1', since, 'optimistic-1', 't1-user-1')).toBeUndefined();
        // A resend of it (another frame, no row of its own): the row is the proof.
        expect((q.get('t1', since, 'optimistic-1', '') as { id: string }).id).toBe('t1-user-1');
        expect((q.get('t1', since, 'optimistic-1', 't1-user-2') as { id: string }).id).toBe('t1-user-1');
        // Other thread, other id, too old: nothing.
        expect(q.get('t2', since, 'optimistic-1', '')).toBeUndefined();
        expect(q.get('t1', since, 'optimistic-2', '')).toBeUndefined();
        expect(q.get('t1', '2026-12-02T03:00:00.000Z', 'optimistic-1', '')).toBeUndefined();
    });
});
