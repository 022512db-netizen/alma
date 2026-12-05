import { describe, it, expect, beforeEach } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import type { UIMessage } from 'ai';
import { DatabaseService } from '../database-sqlite';
import { formatMessageUri, formatReferenceUri } from '../../shared/lib/references/core';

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

describe('streamed assistant messages (skipFtsIndex writes + settle reindex)', () => {
    it('settle-time reindexMessageSearchIndex picks up tokens the stream wrote', () => {
        // First chunk: no token yet (this is what the initial insert indexes).
        const [m] = db.addMessage(threadId, uiMsg('a1', 'assistant', '好的，'), { appendToActivePath: true });
        expect(db.getReferenceBacklinks(SKILL)).toHaveLength(0);
        // Streaming writes persist with skipFtsIndex — the token arrives here
        // but must NOT be indexed yet (that's the throttled hot path).
        db.addMessage(threadId, uiMsg('a1', 'assistant', `好的，参考 @[browser](${SKILL})`), { skipFtsIndex: true });
        expect(db.getReferenceBacklinks(SKILL)).toHaveLength(0);
        // Turn settles → the one-shot reindex builds the links from stored state.
        db.reindexMessageSearchIndex(m.id);
        const backlinks = db.getReferenceBacklinks(SKILL);
        expect(backlinks).toHaveLength(1);
        expect(backlinks[0].role).toBe('assistant');
        expect(backlinks[0].thread_id).toBe(threadId);
    });

    it('reindex is a no-op for missing messages', () => {
        expect(() => db.reindexMessageSearchIndex('nope--missing')).not.toThrow();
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

    it('renames snippets without changing their text or id and searches the new name', () => {
        db.createReferenceSnippet({ id: 'snip-rename', threadId, text: 'original reading workflow', textHash: 'h', title: null });
        const renamed = db.updateReferenceSnippetTitle('snip-rename', '陪我读');

        expect(renamed).toMatchObject({ id: 'snip-rename', title: '陪我读', text: 'original reading workflow' });
        expect(db.listReferenceSnippets({ query: '陪我读' }).map(s => s.id)).toEqual(['snip-rename']);
    });
});

describe('object body edges (prompt/snippet author outgoing links)', () => {
    it('indexes a prompt body that references another object', () => {
        const p = db.createPrompt({ name: 'rule', content: `always run on @[VPS](${HOST})` });
        const promptUri = formatReferenceUri('prompt', p.id);
        // The prompt itself is the "from" of a body edge → the host.
        expect(db.getReferenceOutlinks(promptUri).map(o => o.to_uri)).toContain(HOST);
        // And the host sees the prompt as a backlink.
        expect(db.getReferenceBacklinks(HOST).some(b => b.from_uri === promptUri && b.source === 'body')).toBe(true);
    });

    it('re-indexes a prompt body on edit and reaps on delete', () => {
        const p = db.createPrompt({ name: 'rule', content: `on @[VPS](${HOST})` });
        const promptUri = formatReferenceUri('prompt', p.id);
        expect(db.getReferenceOutlinks(promptUri)).toHaveLength(1);
        db.updatePrompt(p.id, { content: `use @[browser](${SKILL})` });
        expect(db.getReferenceOutlinks(promptUri).map(o => o.to_uri)).toEqual([SKILL]);
        db.deletePrompt(p.id);
        expect(db.getReferenceOutlinks(promptUri)).toHaveLength(0);
    });

    it('snippet body edges are indexed at creation', () => {
        db.createReferenceSnippet({ id: 'snip-b', threadId, text: `see @[browser](${SKILL})`, textHash: 'h' });
        const snipUri = formatReferenceUri('snippet', 'snip-b');
        expect(db.getReferenceOutlinks(snipUri).map(o => o.to_uri)).toContain(SKILL);
    });
});

describe('manual object↔object links (DB layer)', () => {
    it('creates, lists (both directions) and removes a manual link', () => {
        db.addManualReferenceLink({ fromUri: SKILL, toUri: HOST, toKind: 'host', label: 'runs on' });
        // outgoing from skill
        expect(db.getReferenceOutlinks(SKILL).some(o => o.to_uri === HOST && o.source === 'manual')).toBe(true);
        // incoming to host — visible via related (both directions)
        const relatedToHost = db.getRelatedReferenceLinks(HOST);
        expect(relatedToHost.some(r => r.from_uri === SKILL && r.source === 'manual')).toBe(true);
        expect(db.deleteManualReferenceLink(SKILL, HOST)).toBe(true);
        expect(db.getReferenceOutlinks(SKILL)).toHaveLength(0);
    });

    it('manual and body edges coexist on the same from_uri', () => {
        const p = db.createPrompt({ name: 'rule', content: `on @[VPS](${HOST})` });
        const promptUri = formatReferenceUri('prompt', p.id);
        db.addManualReferenceLink({ fromUri: promptUri, toUri: SKILL, toKind: 'skill' });
        const outs = db.getReferenceOutlinks(promptUri);
        expect(outs.map(o => o.to_uri).sort()).toEqual([HOST, SKILL].sort());
        expect(outs.find(o => o.to_uri === HOST)!.source).toBe('body');
        expect(outs.find(o => o.to_uri === SKILL)!.source).toBe('manual');
        // Re-indexing the body must not drop the manual edge.
        db.updatePrompt(p.id, { content: 'no refs now' });
        expect(db.getReferenceOutlinks(promptUri).map(o => o.to_uri)).toEqual([SKILL]);
    });
});
