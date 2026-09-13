import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { DatabaseService } from './database-sqlite';

let db: DatabaseService;
beforeEach(async () => {
    const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-thread-search-scope-'));
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = path.join(directory, 'test.db');
    await db.initialize();
});
afterEach(() => {
    vi.restoreAllMocks();
    db.close();
});
describe('thread search source scope in actual SQLite', () => {
    it('returns persisted project membership, filters before reading out-of-scope bodies', () => {
        const project = db.createWorkspace({ name: 'Project shared name', path: '/self-test/project-a' });
        const other = db.createWorkspace({ name: 'Other project', path: '/self-test/project-b' });
        const a = db.createThread('Scope fixture A');
        const b = db.createThread('Scope fixture B');
        const c = db.createThread('Scope fixture Project shared name');
        db.updateThread(a.id, { workspaceId: project.id });
        db.updateThread(b.id, { workspaceId: other.id });
        for (const thread of [a, b, c])
            db.addMessage(thread.id, { id: `source-${thread.id}`, role: 'user', parts: [{ type: 'text', text: 'Scope fixture original record' }] });
        const read = vi.spyOn(db, 'getMessagesByThreadId');
        const scoped = db.searchThreads('Scope fixture', { workspaceId: project.id });
        expect(scoped.map(row => row.id)).toEqual([a.id]);
        expect(scoped[0]).toMatchObject({ workspaceId: project.id, workspaceName: project.name });
        expect(read.mock.calls.map(call => call[0])).toEqual([a.id]);
        read.mockClear();
        expect(db.searchThreads('Scope fixture', { workspaceId: 'missing-project' })).toEqual([]);
        expect(read).not.toHaveBeenCalled();
        const unscoped = db.searchThreads('Scope fixture');
        expect(unscoped).toHaveLength(3);
        expect(unscoped.find(row => row.id === c.id)).toMatchObject({ workspaceId: null, workspaceName: null });
        read.mockClear();
        const discovery = db.searchThreads('Scope fixture', { metadataOnly: true });
        expect(discovery).toHaveLength(3);
        expect(discovery.every(row => row.messages.length === 0)).toBe(true);
        expect(read).not.toHaveBeenCalled();
    });
    it('rejects nonexistent project membership without corrupting the original source', () => {
        const thread = db.createThread('Orphan fixture');
        expect(() => db.updateThread(thread.id, { workspaceId: 'removed-project' })).toThrow('FOREIGN KEY');
        db.addMessage(thread.id, { id: 'orphan-record', role: 'user', parts: [{ type: 'text', text: 'Orphan fixture' }] });
        expect(db.searchThreads('Orphan fixture')[0]).toMatchObject({ workspaceId: null, workspaceName: null });
    });
});
