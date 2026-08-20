import { describe, it, expect, beforeEach } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import type { UIMessage } from 'ai';
import { DatabaseService } from '../database-sqlite';
import { formatMessageUri, formatReferenceUri } from '../../src/lib/references/core';

/**
 * References (双链) DB layer: the message-write hook must keep reference_links
 * in step with edits (slot-addressed), backlinks must resolve to the current
 * version of a slot, and thread/message deletion must reap links.
 *
 * Runs against the REAL DatabaseService on the Electron better-sqlite3 binding
 * (see vitest.electron.config.ts).
 */

const uiMsg = (id: string, role: 'user' | 'assistant', text: string): UIMessage => ({ id, role, parts: [{ type: 'text', text }] }) as UIMessage;

let db: DatabaseService;
let threadId: string;

beforeEach(async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-refs-etest-'));
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = path.join(dir, 'test.db');
    await db.initialize();
    threadId = db.createThread('refs').id;
});

const HOST = formatReferenceUri('host', 'h1');
const SKILL = formatReferenceUri('skill', 'browser');

describe('reference link indexing via the message-write hook', () => {
    it('indexes tokens on insert and exposes backlinks', () => {
        const [m] = db.addMessage(threadId, uiMsg('u1', 'user', `run on @[VPS](${HOST}) with @[browser](${SKILL})`), { appendToActivePath: true });
        const hostBacklinks = db.getReferenceBacklinks(HOST);
        expect(hostBacklinks).toHaveLength(1);
        expect(hostBacklinks[0].thread_id).toBe(threadId);
        expect(hostBacklinks[0].slot_id).toBe(m.slotId || m.id);
        expect(hostBacklinks[0].label).toBe('VPS');
        expect(db.getReferenceBacklinks(SKILL)).toHaveLength(1);
        expect(db.countReferenceBacklinks([HOST, SKILL])).toEqual({ [HOST]: 1, [SKILL]: 1 });
    });

    it('re-indexes when a message is edited (removed refs disappear, added refs appear)', () => {
        const [m] = db.addMessage(threadId, uiMsg('u1', 'user', `on @[VPS](${HOST})`), { appendToActivePath: true });
        expect(db.getReferenceBacklinks(HOST)).toHaveLength(1);
        db.updateMessageContent(m.id, uiMsg('u1', 'user', `use @[browser](${SKILL}) only`));
        expect(db.getReferenceBacklinks(HOST)).toHaveLength(0);
        expect(db.getReferenceBacklinks(SKILL)).toHaveLength(1);
    });

    it('keeps one edge per (from,to) even if a token repeats', () => {
        db.addMessage(threadId, uiMsg('u1', 'user', `@[a](${HOST}) and @[b](${HOST})`), { appendToActivePath: true });
        expect(db.getReferenceBacklinks(HOST)).toHaveLength(1);
    });

    it('ignores self-references', () => {
        const [m] = db.addMessage(threadId, uiMsg('u1', 'user', 'hi'), { appendToActivePath: true });
        const selfUri = formatMessageUri(threadId, m.slotId || m.id);
        db.updateMessageContent(m.id, uiMsg('u1', 'user', `see @[me](${selfUri})`));
        expect(db.getReferenceOutlinks(selfUri)).toHaveLength(0);
    });
});

describe('slot resolution', () => {
    it('resolveMessageBySlot follows edits to the active-path version', () => {
        const [m] = db.addMessage(threadId, uiMsg('u1', 'user', `first @[VPS](${HOST})`), { appendToActivePath: true });
        const slotId = m.slotId || m.id;
        // Edit in place at the same slot (retry/edit path).
        const [v2] = db.addMessage(threadId, uiMsg('u1v2', 'user', `second @[VPS](${HOST})`), { appendToActivePath: true, replaceAtMessageId: m.id, slotId });
        const resolved = db.resolveMessageBySlot(threadId, slotId);
        expect(resolved?.id).toBe(v2.id);
        // A backlink for the slot resolves to the current version's text.
        const backlinks = db.getReferenceBacklinks(HOST);
        // Both versions carry the token, but they share the slot; the newest wins for text.
        const current = db.resolveMessageBySlot(threadId, backlinks[backlinks.length - 1].slot_id!);
        expect(current?.id).toBe(v2.id);
    });
});

describe('reaping', () => {
    it('deleteMessage removes its outgoing links', () => {
        const [m] = db.addMessage(threadId, uiMsg('u1', 'user', `@[VPS](${HOST})`), { appendToActivePath: true });
        expect(db.getReferenceBacklinks(HOST)).toHaveLength(1);
        db.deleteMessage(m.id);
        expect(db.getReferenceBacklinks(HOST)).toHaveLength(0);
    });

    it('deleteThread removes all links and snippets of the thread', () => {
        db.addMessage(threadId, uiMsg('u1', 'user', `@[VPS](${HOST})`), { appendToActivePath: true });
        db.createReferenceSnippet({ id: 'snip-1', threadId, text: 'keep me', textHash: 'x' });
        expect(db.getReferenceBacklinks(HOST)).toHaveLength(1);
        expect(db.getReferenceSnippet('snip-1')).toBeDefined();
        db.deleteThread(threadId);
        expect(db.getReferenceBacklinks(HOST)).toHaveLength(0);
        expect(db.getReferenceSnippet('snip-1')).toBeUndefined();
    });
});

describe('snippets', () => {
    it('creates, lists and deletes snippets', () => {
        const row = db.createReferenceSnippet({ id: 'snip-1', threadId, text: 'the iron law', textHash: 'h', title: 'law' });
        expect(row.title).toBe('law');
        expect(db.listReferenceSnippets({ threadId }).map(s => s.id)).toContain('snip-1');
        expect(db.listReferenceSnippets({ query: 'iron' }).map(s => s.id)).toContain('snip-1');
        expect(db.listReferenceSnippets({ query: 'nomatch' })).toHaveLength(0);
        expect(db.deleteReferenceSnippet('snip-1')).toBe(true);
        expect(db.getReferenceSnippet('snip-1')).toBeUndefined();
    });
});
