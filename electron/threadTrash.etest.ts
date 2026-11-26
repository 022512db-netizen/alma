import { describe, it, expect, beforeEach } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import type { UIMessage } from 'ai';
import { app } from './headless/electron-shim';
import { DatabaseService, THREAD_TRASH_RETENTION_DAYS } from './database-sqlite';
/**
 * Recently Deleted (thread_trash): deleteThread keeps a copy of the chat for
 * 30 days, restoreTrashedThread puts it back as it was, a permanent delete and
 * the purge leave nothing behind.
 *
 * Runs against the REAL DatabaseService on the Node better-sqlite3 binding
 * (see vitest.native.config.ts).
 */

const uiMsg = (id: string, role: 'user' | 'assistant', text: string): UIMessage => ({ id, role, parts: [{ type: 'text', text }] }) as UIMessage;

let db: DatabaseService;

beforeEach(async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-trash-etest-'));
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = path.join(dir, 'test.db');
    await db.initialize();
});

const sqlite = () => db.getSqlite()!;
const count = (table: string, threadId: string) => (sqlite().prepare(`SELECT count(*) AS n FROM ${table} WHERE thread_id = ?`).get(threadId) as { n: number }).n;

let seeded = 0;
function seedThread(title = 'Trip plans') {
    const thread = db.createThread(title);
    const n = ++seeded;
    db.addMessage(thread.id, uiMsg(`u${n}`, 'user', 'where should we go in kyoto'), { appendToActivePath: true });
    db.addMessage(thread.id, uiMsg(`a${n}`, 'assistant', 'fushimi inari early in the morning'), { appendToActivePath: true });
    sqlite().prepare('INSERT INTO turn_contexts (message_id, thread_id, memory, dynamic, created_at) VALUES (?, ?, ?, ?, ?)').run(`u${n}`, thread.id, 'mem', 'dyn', new Date().toISOString());
    db.updateThread(thread.id, { isFavorited: true, metadata: { note: 'kept' } });
    return db.getThreadById(thread.id)!;
}

describe('thread trash', () => {
    it('delete → Recently Deleted → restore round-trips the chat', () => {
        const seededThread = seedThread();
        const messagesBefore = db.getThreadWithMessages(seededThread.id)!.messages;
        // Read after getThreadWithMessages, which settles the stored activePath metadata.
        const before = db.getThreadById(seededThread.id)!;
        expect(messagesBefore).toHaveLength(2);

        expect(db.deleteThread(before.id)).toBe(true);
        expect(db.getThreadById(before.id)).toBeUndefined();
        expect(count('chat_messages', before.id)).toBe(0);
        expect(count('messages_fts', before.id)).toBe(0);

        const listed = db.listTrashedThreads();
        expect(listed).toHaveLength(1);
        expect(listed[0]).toMatchObject({ id: before.id, title: 'Trip plans', messageCount: 2 });
        expect(Date.parse(listed[0].expiresAt) - Date.parse(listed[0].deletedAt)).toBe(THREAD_TRASH_RETENTION_DAYS * 24 * 60 * 60 * 1000);
        expect(db.isThreadTrashed(before.id)).toBe(true);

        const restored = db.restoreTrashedThread(before.id);
        expect(restored.status).toBe('restored');
        const after = db.getThreadById(before.id)!;
        expect(after).toEqual(before);
        expect(db.getThreadWithMessages(before.id)!.messages.map(m => [m.id, m.message])).toEqual(messagesBefore.map(m => [m.id, m.message]));
        expect(count('turn_contexts', before.id)).toBe(1);
        // The search index is rebuilt.
        expect(count('messages_fts', before.id)).toBe(2);
        expect(db.listTrashedThreads()).toHaveLength(0);
        expect(db.isThreadTrashed(before.id)).toBe(false);
    });

    it('restoring twice or a live id is refused without writing', () => {
        const t = seedThread();
        expect(db.restoreTrashedThread(t.id).status).toBe('missing');
        db.deleteThread(t.id);
        expect(db.restoreTrashedThread(t.id).status).toBe('restored');
        expect(db.restoreTrashedThread(t.id).status).toBe('missing');
    });

    it('detaches a workspace deleted while the chat was in the trash', () => {
        const ws = db.createWorkspace({ name: 'proj', path: fs.mkdtempSync(path.join(os.tmpdir(), 'alma-trash-ws-')) });
        const t = db.createThread('in project', undefined, ws.id);
        db.deleteThread(t.id);
        db.deleteWorkspace(ws.id);
        expect(db.restoreTrashedThread(t.id).status).toBe('restored');
        expect(db.getThreadById(t.id)!.workspaceId).toBeNull();
    });

    it('a permanent delete and an incognito chat skip the trash', () => {
        const a = seedThread('a');
        expect(db.deleteThread(a.id, { permanent: true })).toBe(true);
        const b = db.createThread('b');
        db.updateThread(b.id, { isIncognito: true });
        expect(db.deleteThread(b.id)).toBe(true);
        expect(db.listTrashedThreads()).toHaveLength(0);
        expect(db.getThreadById(a.id)).toBeUndefined();
    });

    it('purges entries after 30 days, and on demand', () => {
        const old = seedThread('old');
        const fresh = seedThread('fresh');
        db.deleteThread(old.id);
        db.deleteThread(fresh.id);
        const longAgo = new Date(Date.now() - (THREAD_TRASH_RETENTION_DAYS + 1) * 24 * 60 * 60 * 1000).toISOString();
        sqlite().prepare('UPDATE thread_trash SET deleted_at = ? WHERE thread_id = ?').run(longAgo, old.id);

        const purged = db.purgeExpiredTrashedThreads();
        expect(purged.map(p => p.threadId)).toEqual([old.id]);
        expect(db.listTrashedThreads().map(t => t.id)).toEqual([fresh.id]);
        expect(db.restoreTrashedThread(old.id).status).toBe('missing');

        expect(db.purgeTrashedThread(fresh.id)).toEqual({ workspaceIds: [] });
        expect(db.purgeTrashedThread(fresh.id)).toBeNull();
        expect(db.listTrashedThreads()).toHaveLength(0);
    });

    it('keeps a trashed chat’s own folder until it is purged', () => {
        // A temporary (incognito-style) chat folder under userData/workspaces.
        const ws = db.createWorkspace({ name: 'tmp', path: path.join(app.getPath('userData'), 'workspaces', 'trash-etest'), isTemporary: true, showInList: false });
        const t = db.createThread('temp chat', undefined, ws.id);
        db.deleteThread(t.id);
        expect(db.orphanedChatWorkspace(ws.id)).toBeNull();
        expect(db.purgeTrashedThread(t.id)).toEqual({ workspaceIds: [ws.id] });
        expect(db.orphanedChatWorkspace(ws.id)?.id).toBe(ws.id);
    });
});
