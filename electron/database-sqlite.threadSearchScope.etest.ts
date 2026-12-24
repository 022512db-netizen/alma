import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { DatabaseService, searchHitSnippet } from './database-sqlite';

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
    it("never finds a bot room member's hidden thread, by title or by what it says (postmortem 450)", () => {
        const chat = db.createThread('Lane fixture chat');
        const lane = db.createThread('Lane fixture lane');
        const word = db.createThread('Lane fixture word');
        db.updateThread(lane.id, { metadata: { botLane: { botId: 'alma', roomThreadId: 'room' } } });
        db.updateThread(word.id, { metadata: { note: '"botLane"' } });
        for (const thread of [chat, lane, word])
            db.addMessage(thread.id, { id: `lane-${thread.id}`, role: 'user', parts: [{ type: 'text', text: 'quarterly paragraph' }] });
        const shown = [chat.id, word.id].sort();
        for (const query of ['Lane fixture', 'quarterly paragraph', 'La'])
            expect(db.searchThreads(query).map(row => row.id).sort()).toEqual(shown);
    });
    it('rejects nonexistent project membership without corrupting the original source', () => {
        const thread = db.createThread('Orphan fixture');
        expect(() => db.updateThread(thread.id, { workspaceId: 'removed-project' })).toThrow('FOREIGN KEY');
        db.addMessage(thread.id, { id: 'orphan-record', role: 'user', parts: [{ type: 'text', text: 'Orphan fixture' }] });
        expect(db.searchThreads('Orphan fixture')[0]).toMatchObject({ workspaceId: null, workspaceName: null });
    });
    it('scopes to the project before the candidate caps, so other projects cannot crowd out its match', () => {
        const project = db.createWorkspace({ name: 'Target', path: '/self-test/target' });
        const other = db.createWorkspace({ name: 'Noise', path: '/self-test/noise' });
        const target = db.createThread('Target thread');
        db.updateThread(target.id, { workspaceId: project.id });
        db.addMessage(target.id, { id: 'target-hit', role: 'user', parts: [{ type: 'text', text: 'crowded keyword here' }] });
        const noise = db.createThread('Noise thread');
        db.updateThread(noise.id, { workspaceId: other.id });
        for (let i = 0; i < 1001; i++)
            db.addMessage(noise.id, { id: `noise-${i}`, role: 'user', parts: [{ type: 'text', text: 'crowded keyword crowded keyword again' }] });
        expect(db.searchThreads('crowded keyword', { workspaceId: project.id, metadataOnly: true }).map(row => row.id)).toEqual([target.id]);
    });

    it('returns short excerpts of the matching messages when asked', () => {
        const thread = db.createThread('AI 信息焦虑');
        const body = `${'前文'.repeat(80)}人需要理解 AI 执行的中间过程${'后文'.repeat(120)}`;
        db.addMessage(thread.id, { id: 'hit-1', role: 'assistant', parts: [{ type: 'text', text: body }] });
        const [row] = db.searchThreads('中间过程', { metadataOnly: true, hits: 2 });
        expect(row.hits).toHaveLength(1);
        expect(row.hits![0]).toMatchObject({ messageId: 'hit-1', role: 'assistant' });
        expect(row.hits![0].snippet).toContain('人需要理解 AI 执行的中间过程');
        expect(row.hits![0].snippet.length).toBeLessThan(220);
        expect(db.searchThreads('中间过程', { metadataOnly: true })[0].hits).toBeUndefined();
    });
});

describe('searchHitSnippet', () => {
    it('centres on the query, falling back to one of its words', () => {
        expect(searchHitSnippet('alpha beta gamma', 'beta')).toBe('alpha beta gamma');
        expect(searchHitSnippet(`${'x'.repeat(100)} needle ${'y'.repeat(200)}`, 'missing needle', 10, 20)).toBe(`…${'x'.repeat(9)} needle ${'y'.repeat(13)}…`);
    });
});
