import { describe, expect, it } from 'vitest';
import {
    autoCleanupWorktrees,
    sweepWorktrees,
    worktreeDone,
    type WorktreeCandidate,
    type WorktreeCleanupStore,
    type WorktreeThread,
} from './worktree-auto-cleanup';

const NOW = new Date('2026-12-10T12:00:00.000Z');
const OLD = '2026-12-01T00:00:00.000Z';
const ARCHIVED = JSON.stringify({ gtdStatus: 'archived', archivedFrom: 'inbox' });

function ws(id: string, over: Partial<WorktreeCandidate> = {}): WorktreeCandidate {
    return { id, path: `/repo-wt/${id}`, parent_workspace_id: 'parent', parent_path: '/repo', created_at: OLD, ...over };
}

function th(id: string, over: Partial<WorktreeThread> = {}): WorktreeThread {
    return { id, metadata: ARCHIVED, is_generating: 0, updated_at: OLD, ...over };
}

function store(
    list: WorktreeCandidate[],
    threads: Record<string, WorktreeThread[]>,
    opts: { refuse?: Set<string>; missing?: Set<string> } = {}
) {
    const removed: string[] = [];
    const retired: [string, string][] = [];
    const s: WorktreeCleanupStore = {
        candidates: () => list,
        threads: id => threads[id] ?? [],
        exists: p => !opts.missing?.has(p),
        removeWorktree: async (_parent, path) => {
            if (opts.refuse?.has(path)) throw new Error(`fatal: '${path}' contains modified or untracked files, use --force to delete it`);
            removed.push(path);
        },
        retire: (id, parentId) => {
            retired.push([id, parentId]);
            return true;
        },
    };
    return { s, removed, retired };
}

describe('autoCleanupWorktrees setting', () => {
    it('is on only when general.autoCleanupWorktrees is true', () => {
        expect(autoCleanupWorktrees(undefined)).toBe(false);
        expect(autoCleanupWorktrees({ general: {} })).toBe(false);
        expect(autoCleanupWorktrees({ general: { autoCleanupWorktrees: 'true' } })).toBe(false);
        expect(autoCleanupWorktrees({ general: { autoCleanupWorktrees: true } })).toBe(true);
    });
});

describe('worktreeDone', () => {
    it('takes a worktree whose chats are all archived, or that has none left', () => {
        expect(worktreeDone(ws('a'), [th('1'), th('2')], NOW)).toBe(true);
        expect(worktreeDone(ws('a'), [], NOW)).toBe(true);
    });

    it('keeps one with a chat still in the list', () => {
        expect(worktreeDone(ws('a'), [th('1'), th('2', { metadata: JSON.stringify({ gtdStatus: 'inbox' }) })], NOW)).toBe(false);
        expect(worktreeDone(ws('a'), [th('1', { metadata: null })], NOW)).toBe(false);
    });

    it('keeps one with a chat generating, by the column or the live map', () => {
        expect(worktreeDone(ws('a'), [th('1', { is_generating: 1 })], NOW)).toBe(false);
        expect(worktreeDone(ws('a'), [th('1')], NOW, id => id === '1')).toBe(false);
    });

    it('keeps one made or used within the last hour', () => {
        expect(worktreeDone(ws('a', { created_at: '2026-12-10T11:30:00.000Z' }), [], NOW)).toBe(false);
        expect(worktreeDone(ws('a'), [th('1', { updated_at: '2026-12-10T11:45:00.000Z' })], NOW)).toBe(false);
    });

    it('keeps one whose parent project is unknown', () => {
        expect(worktreeDone(ws('a', { parent_path: null }), [], NOW)).toBe(false);
    });
});

describe('sweepWorktrees', () => {
    it('removes finished worktrees without --force and moves their chats to the parent', async () => {
        const { s, removed, retired } = store([ws('a'), ws('b')], { a: [th('1')], b: [th('2', { metadata: null })] });
        const broadcast: string[] = [];
        const ids = await sweepWorktrees(s, NOW, { broadcast: id => broadcast.push(id) });
        expect(ids).toEqual(['a']);
        expect(removed).toEqual(['/repo-wt/a']);
        expect(retired).toEqual([['a', 'parent']]);
        expect(broadcast).toEqual(['a']);
    });

    it('keeps a worktree git refuses to remove (uncommitted or untracked changes)', async () => {
        const logs: string[] = [];
        const { s, removed, retired } = store([ws('a')], { a: [th('1')] }, { refuse: new Set(['/repo-wt/a']) });
        const ids = await sweepWorktrees(s, NOW, { log: m => logs.push(m) });
        expect(ids).toEqual([]);
        expect(removed).toEqual([]);
        expect(retired).toEqual([]);
        expect(logs[0]).toContain('kept /repo-wt/a');
    });

    it('drops the row of a finished worktree whose folder is already gone', async () => {
        const { s, removed, retired } = store([ws('a')], {}, { missing: new Set(['/repo-wt/a']) });
        expect(await sweepWorktrees(s, NOW)).toEqual(['a']);
        expect(removed).toEqual([]);
        expect(retired).toEqual([['a', 'parent']]);
    });

    it('does nothing while the parent project folder is missing', async () => {
        const { s, removed, retired } = store([ws('a')], {}, { missing: new Set(['/repo']) });
        expect(await sweepWorktrees(s, NOW)).toEqual([]);
        expect(removed).toEqual([]);
        expect(retired).toEqual([]);
    });
});
