import { describe, expect, it } from 'vitest';
import { GoPersonalAgent, personalHostOp } from './goBridge';
import { noticeMessageId, postPersonalNotice, type NoticeStore } from './notice';
import type { PersonalHost } from './personalAgent';

type Row = { id: string; threadId: string; text: string };

/** A chat_messages table in memory: the row id is `${threadId}--${uiId}`, as addMessage keys it. */
function fakeStore(busy = () => false) {
    const rows = new Map<string, Row>();
    const path: string[] = [];
    let n = 0;
    const broadcasts: string[] = [];
    const store: NoticeStore<Row> = {
        threadActivePath: id => (id === 'main' ? [...path] : null),
        getMessageById: id => rows.get(id),
        busy,
        generateId: () => `g${++n}`,
        addMessage: (threadId, message) => {
            const row = { id: `${threadId}--${message.id}`, threadId, text: message.parts[0].text };
            rows.set(row.id, row);
            path.push(row.id);
            return row;
        },
        broadcast: saved => broadcasts.push(saved.id),
    };
    return { store, rows, broadcasts };
}

function agentOver(store: NoticeStore<Row>) {
    const host = {
        postNotice: (threadId, text, meta, replyTo, noticeId) => postPersonalNotice(store, threadId, text, meta, replyTo, noticeId),
    } as Partial<PersonalHost> as PersonalHost;
    return new GoPersonalAgent(async () => ({ result: null }), host, '/state');
}

const post = (noticeId?: string, text = 'Done: the report is shipped.') => ({
    op: 'postNotice',
    threadId: 'main',
    text,
    meta: { type: 'report', runId: 'r1', status: 'done' },
    ...(noticeId ? { noticeId } : {}),
});

describe('personal notice idempotency (Discord: 顺子)', () => {
    it('posts overlapping retries of one key once, and different keys twice', async () => {
        const { store, rows, broadcasts } = fakeStore();
        const agent = agentOver(store);
        // Go timed out 27 times; every one of those requests still reaches Node.
        const ids = await Promise.all(Array.from({ length: 28 }, () => personalHostOp(agent, {}, post('a1b2c3d4e5f6a1b2c3d4e5f6'))));
        expect(rows.size).toBe(1);
        expect(broadcasts).toHaveLength(1);
        expect(new Set(ids)).toEqual(new Set(['main--pn-a1b2c3d4e5f6a1b2c3d4e5f6']));

        await personalHostOp(agent, {}, post('ffffffffffffffffffffffff', 'Another report'));
        expect(rows.size).toBe(2);
        expect(broadcasts).toHaveLength(2);
    });

    it('finds a keyed notice in the DB after a restart, even while the thread is busy', () => {
        let busy = false;
        const { store, rows, broadcasts } = fakeStore(() => busy);
        const first = postPersonalNotice(store, 'main', 'hi', { type: 'message' }, undefined, 'k0000000001');
        busy = true;
        // A fresh agent (no in-memory keys) retrying the same notice.
        expect(postPersonalNotice(store, 'main', 'hi', { type: 'message' }, undefined, 'k0000000001')).toBe(first);
        expect(postPersonalNotice(store, 'main', 'hi', { type: 'message' }, undefined, 'k0000000002')).toBe(null);
        expect(rows.size).toBe(1);
        expect(broadcasts).toEqual([first]);
    });

    it('keeps posting a fresh message per call without a usable key', () => {
        const { store, rows } = fakeStore();
        postPersonalNotice(store, 'main', 'a', { type: 'message' }, undefined);
        postPersonalNotice(store, 'main', 'a', { type: 'message' }, undefined, 'bad key!');
        expect(rows.size).toBe(2);
        expect(noticeMessageId('short')).toBe(null);
        expect(noticeMessageId('0123456789abcdef01234567')).toBe('pn-0123456789abcdef01234567');
        expect(postPersonalNotice(store, 'gone', 'a', { type: 'message' }, undefined, 'k0000000003')).toBe(null);
    });
});
