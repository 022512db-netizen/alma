import { beforeEach, describe, expect, it } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { DatabaseService } from './database-sqlite';

let db: DatabaseService;

beforeEach(async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-sidebar-pin-etest-'));
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = path.join(dir, 'test.db');
    await db.initialize();
});

describe('sidebar pin slots', () => {
    it('atomically replaces the occupant while leaving the thread itself intact', () => {
        const first = db.createThread('first');
        const replacement = db.createThread('replacement');

        expect(db.setThreadSidebarPin(first.id, 1)?.thread.sidebarPinSlot).toBe(1);
        const result = db.setThreadSidebarPin(replacement.id, 1);

        expect(result?.replacedThreadId).toBe(first.id);
        expect(result?.thread.sidebarPinSlot).toBe(1);
        expect(db.getThreadById(first.id)).toMatchObject({ id: first.id, sidebarPinSlot: null });
        expect(db.getThreadById(replacement.id)).toMatchObject({ id: replacement.id, sidebarPinSlot: 1 });
    });

    it('unpins without replacing another slot', () => {
        const first = db.createThread('first');
        const second = db.createThread('second');
        db.setThreadSidebarPin(first.id, 1);
        db.setThreadSidebarPin(second.id, 2);

        expect(db.setThreadSidebarPin(first.id, null)?.replacedThreadId).toBeNull();
        expect(db.getThreadById(first.id)?.sidebarPinSlot).toBeNull();
        expect(db.getThreadById(second.id)?.sidebarPinSlot).toBe(2);
    });
});
