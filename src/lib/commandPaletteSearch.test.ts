import { beforeEach, describe, expect, it } from 'vitest';
import type { FileTreeNode } from '@/services/workspaceApiClient';
import { forgetQuery, loadRecentQueries, matchProjectFiles, rememberQuery } from './commandPaletteSearch';

describe('command palette recent searches', () => {
    beforeEach(() => {
        const store = new Map<string, string>();
        globalThis.localStorage = {
            getItem: k => store.get(k) ?? null,
            setItem: (k, v) => void store.set(k, v),
            removeItem: k => void store.delete(k),
            clear: () => store.clear(),
            key: () => null,
            length: 0,
        } as Storage;
    });

    it('keeps newest first, dedupes case-insensitively and caps the list', () => {
        for (const q of ['alpha', 'beta', 'gamma', 'delta', 'eps', 'zeta', 'eta']) rememberQuery(q);
        rememberQuery('BETA');
        const recent = loadRecentQueries();
        expect(recent[0]).toBe('BETA');
        expect(recent.filter(q => q.toLowerCase() === 'beta')).toHaveLength(1);
        expect(recent).toHaveLength(6);
    });

    it('ignores one-letter queries and can forget one', () => {
        rememberQuery(' x ');
        rememberQuery('compaction');
        expect(loadRecentQueries()).toEqual(['compaction']);
        expect(forgetQuery('compaction')).toEqual([]);
    });
});

describe('command palette project files', () => {
    const f = (p: string): FileTreeNode => ({ name: p.split('/').pop()!, path: p, type: 'file' });
    const tree: FileTreeNode[] = [
        f('README.md'),
        {
            name: 'src',
            path: 'src',
            type: 'directory',
            children: [f('src/chat/ChatLayout.tsx'), f('src/lib/layout.ts'), f('src/lib/chatLayoutState.ts')],
        },
    ];

    it('ranks name matches above path-only matches and skips directories', () => {
        expect(matchProjectFiles(tree, 'layout').map(m => m.path)).toEqual(['src/lib/layout.ts', 'src/chat/ChatLayout.tsx', 'src/lib/chatLayoutState.ts']);
        expect(matchProjectFiles(tree, 'src').every(m => m.path !== 'src')).toBe(true);
    });

    it('requires every term and reports the parent directory', () => {
        expect(matchProjectFiles(tree, 'chat state')).toEqual([{ path: 'src/lib/chatLayoutState.ts', name: 'chatLayoutState.ts', dir: 'src/lib' }]);
        expect(matchProjectFiles(tree, 'readme')[0].dir).toBe('');
    });
});
