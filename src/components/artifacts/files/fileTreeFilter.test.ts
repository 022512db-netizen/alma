import { describe, expect, it } from 'vitest';
import type { FileTreeNode } from '@/contexts/artifactWorkspaceContextDef';
import { filterFileTree, parseFileFilterTokens } from './fileTreeFilter';

const tree: FileTreeNode[] = [
    {
        name: 'src',
        path: 'src',
        type: 'directory',
        children: [
            {
                name: 'components',
                path: 'src/components',
                type: 'directory',
                children: [
                    { name: 'Button.tsx', path: 'src/components/Button.tsx', type: 'file' },
                    { name: 'Dialog.tsx', path: 'src/components/Dialog.tsx', type: 'file' },
                ],
            },
            { name: 'main.ts', path: 'src/main.ts', type: 'file' },
        ],
    },
    {
        name: 'docs',
        path: 'docs',
        type: 'directory',
        children: [{ name: 'button.md', path: 'docs/button.md', type: 'file' }],
    },
];

describe('file tree filtering', () => {
    it('normalises whitespace, case, and Windows separators', () => {
        expect(parseFileFilterTokens('  SRC\\Components   button  ')).toEqual(['src/components', 'button']);
    });

    it('keeps a matching directory collapsed as a result boundary', () => {
        const result = filterFileTree(tree, ['src']);

        expect(result.nodes).toEqual([tree[0]]);
        expect(result.autoExpandedPaths).toEqual(new Set());
        expect(result.matchCount).toBe(1);
    });

    it('only expands the ancestor chain needed to reveal matching files', () => {
        const result = filterFileTree(tree, ['button']);

        expect(result.nodes).toEqual([
            {
                ...tree[0],
                children: [
                    {
                        ...(tree[0].children?.[0] as FileTreeNode),
                        children: [{ name: 'Button.tsx', path: 'src/components/Button.tsx', type: 'file' }],
                    },
                ],
            },
            { ...tree[1], children: [{ name: 'button.md', path: 'docs/button.md', type: 'file' }] },
        ]);
        expect(result.autoExpandedPaths).toEqual(new Set(['src/components', 'src', 'docs']));
    });

    it('supports multi-token path searches without opening unrelated branches', () => {
        const result = filterFileTree(tree, ['src', 'button']);

        expect(result.nodes).toHaveLength(1);
        expect(result.nodes[0].children?.[0].children).toEqual([{ name: 'Button.tsx', path: 'src/components/Button.tsx', type: 'file' }]);
        expect(result.autoExpandedPaths).toEqual(new Set(['src/components', 'src']));
    });

    it('caps broad file matches before they can mount an unbounded result tree', () => {
        const result = filterFileTree(tree, ['.ts'], 2);

        expect(result.matchCount).toBe(2);
        expect(result.isLimited).toBe(true);
    });
});
