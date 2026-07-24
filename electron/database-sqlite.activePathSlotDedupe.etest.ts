import { describe, it, expect, beforeEach } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import type { UIMessage } from 'ai';
import { DatabaseService } from './database-sqlite';

/**
 * activePath slot-dedupe (the "duplicate user message in an old thread" bug).
 *
 * A legal activePath holds at most ONE member per slot; retry/edit versions
 * share a slot and selectVersion swaps which member is on the path. The
 * pre-integrity-check era could persist SEVERAL versions of one slot into the
 * path simultaneously — rendered as adjacent identical bubbles whose action
 * icons differ (per-version metadata), and the extension-only audit could
 * never remove them, so old threads never self-healed. Field evidence: a
 * production DB scan found threads with up to 8 versions of one slot in the
 * path at once.
 *
 * getThreadWithMessages must (a) return the deduped list, keeping the LAST
 * occurrence per slot (= most recently selected version), and (b) persist the
 * sanitized path so the store heals once, not on every read.
 */

const uiMsg = (id: string, role: 'user' | 'assistant'): UIMessage => ({ id, role, parts: [{ type: 'text', text: `text-${id}` }] }) as UIMessage;

let db: DatabaseService;
let threadId: string;

const storedPath = () => ((db.getThreadById(threadId)?.metadata ?? {}) as { activePath?: string[] }).activePath ?? [];

beforeEach(async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-etest-'));
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = path.join(dir, 'test.db');
    await db.initialize();
    threadId = db.createThread('slot-dedupe').id;
});

describe('activePath slot dedupe on read', () => {
    it('collapses multiple same-slot versions to the LAST occurrence and persists the healed path', () => {
        // u1 -> a1, then an edit-resend creates u2 as a SECOND VERSION of u1's slot.
        const [u1] = db.addMessage(threadId, uiMsg('u1', 'user'), { appendToActivePath: true, depth: 0 });
        const [a1] = db.addMessage(threadId, uiMsg('a1', 'assistant'), { appendToActivePath: true, depth: 1, parentId: u1.id });
        const [u2] = db.addMessage(threadId, uiMsg('u2', 'user'), {
            appendToActivePath: true,
            depth: 0,
            slotId: u1.slotId ?? u1.id,
            replaceAtMessageId: u1.id,
        });

        // Simulate the historical corruption: force BOTH versions of the slot
        // into the path simultaneously (the shape the removed integrity check
        // allowed and the extension-only audit can never undo).
        const meta = (db.getThreadById(threadId)!.metadata ?? {}) as Record<string, unknown>;
        db.updateThread(threadId, { metadata: { ...meta, activePath: [u1.id, u2.id, a1.id], _activePathRebuilt: true } });
        expect(storedPath()).toEqual([u1.id, u2.id, a1.id]); // corrupted: two members of one slot

        const thread = db.getThreadWithMessages(threadId)!;

        // (a) Returned messages: exactly one member of the slot — the LAST occurrence (u2).
        expect(thread.messages.map(m => m.id)).toEqual([u2.id, a1.id]);
        // Version chips still see both versions of the slot.
        expect(thread.messages[0].metadata?.versionCount).toBe(2);

        // (b) The healed path is persisted — the store fixed itself once.
        expect(storedPath()).toEqual([u2.id, a1.id]);

        // (c) Second read is stable (no repeated healing, same result).
        const again = db.getThreadWithMessages(threadId)!;
        expect(again.messages.map(m => m.id)).toEqual([u2.id, a1.id]);
    });

    it('keeps a legal path (one member per slot) untouched', () => {
        const [u1] = db.addMessage(threadId, uiMsg('u1', 'user'), { appendToActivePath: true, depth: 0 });
        const [a1] = db.addMessage(threadId, uiMsg('a1', 'assistant'), { appendToActivePath: true, depth: 1, parentId: u1.id });

        const before = storedPath();
        const thread = db.getThreadWithMessages(threadId)!;

        expect(thread.messages.map(m => m.id)).toEqual([u1.id, a1.id]);
        expect(storedPath()).toEqual(before);
    });

    it('heals the extreme field shape: many versions of one slot all in the path', () => {
        const [u1] = db.addMessage(threadId, uiMsg('u1', 'user'), { appendToActivePath: true, depth: 0 });
        const slot = u1.slotId ?? u1.id;
        const versions = [u1.id];
        for (let i = 2; i <= 8; i++) {
            const [v] = db.addMessage(threadId, uiMsg(`u1v${i}`, 'user'), { depth: 0, slotId: slot });
            versions.push(v.id);
        }
        const meta = (db.getThreadById(threadId)!.metadata ?? {}) as Record<string, unknown>;
        db.updateThread(threadId, { metadata: { ...meta, activePath: versions, _activePathRebuilt: true } });

        const thread = db.getThreadWithMessages(threadId)!;

        expect(thread.messages.map(m => m.id)).toEqual([versions[versions.length - 1]]);
        expect(thread.messages[0].metadata?.versionCount).toBe(8);
        expect(storedPath()).toEqual([versions[versions.length - 1]]);
    });
});
