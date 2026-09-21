import { describe, expect, it } from 'vitest';
import {
    CHAT_SPLIT_TREES_STORAGE_KEY,
    branchAt,
    containerOf,
    createChatSplitTreeStore,
    insertPane,
    parseChatSplitTrees,
    removePane,
    setBranchRatios,
    treeOf,
    treesFromFlatGroups,
    treesFromLegacyPairs,
} from './chatSplitTrees';
import { leavesOf } from './chatSplit';

describe('chatSplitTrees', () => {
    it('opens a pair on the dropped side', () => {
        expect(insertPane([], 'a', 'b', 'right')).toEqual([{ axis: 'row', children: ['a', 'b'], ratios: [0.5, 0.5] }]);
        expect(insertPane([], 'a', 'b', 'left')).toEqual([{ axis: 'row', children: ['b', 'a'], ratios: [0.5, 0.5] }]);
        expect(insertPane([], 'a', 'b', 'bottom')[0]).toMatchObject({ axis: 'column', children: ['a', 'b'] });
        expect(insertPane([], 'a', 'b', 'top')[0]).toMatchObject({ axis: 'column', children: ['b', 'a'] });
    });

    it('inserts along the container next to the pane it was dropped on', () => {
        const two = insertPane([], 'a', 'b', 'right');
        expect(insertPane(two, 'a', 'c', 'right')[0].children).toEqual(['a', 'c', 'b']);
        expect(insertPane(two, 'a', 'c', 'left')[0].children).toEqual(['c', 'a', 'b']);
        expect(insertPane(two, 'b', 'c', 'right')[0].children).toEqual(['a', 'b', 'c']);
    });

    it('turns a pane into a container of two when dropped across its axis', () => {
        const two = insertPane([], 'a', 'b', 'right');
        const nested = insertPane(two, 'b', 'c', 'bottom')[0];
        expect(nested).toEqual({ axis: 'row', children: ['a', { axis: 'column', children: ['b', 'c'], ratios: [0.5, 0.5] }], ratios: [0.5, 0.5] });
        const above = insertPane(two, 'a', 'c', 'top')[0];
        expect(above.children[0]).toEqual({ axis: 'column', children: ['c', 'a'], ratios: [0.5, 0.5] });
        // And on along the inner container, or across it again.
        const three = insertPane([nested], 'c', 'd', 'bottom')[0];
        expect(three.children[1]).toMatchObject({ axis: 'column', children: ['b', 'c', 'd'] });
        const deeper = insertPane([nested], 'c', 'd', 'right')[0];
        expect(deeper.children[1]).toMatchObject({ axis: 'column', children: ['b', { axis: 'row', children: ['c', 'd'] }] });
    });

    it('gives the newcomer an equal share and scales the rest', () => {
        const two = setBranchRatios(insertPane([], 'a', 'b', 'right'), 'a', [], [0.75, 0.25]);
        const three = insertPane(two, 'b', 'c', 'right')[0];
        expect(three.ratios?.[0]).toBeCloseTo(0.5);
        expect(three.ratios?.[1]).toBeCloseTo(1 / 6);
        expect(three.ratios?.[2]).toBeCloseTo(1 / 3);
    });

    it('moves a thread that is already placed, across and within trees', () => {
        const ab = insertPane([], 'a', 'b', 'right');
        const abcd = insertPane(insertPane(ab, 'b', 'c', 'right'), 'c', 'd', 'right');
        expect(insertPane(abcd, 'a', 'd', 'left')[0].children).toEqual(['d', 'a', 'b', 'c']);
        const other = insertPane(abcd, 'x', 'b', 'right');
        expect(treeOf(other, 'a')?.children).toEqual(['a', 'c', 'd']);
        expect(treeOf(other, 'b')?.children).toEqual(['x', 'b']);
        // Moving a pane across the axis of its own pair turns the pair.
        expect(insertPane(ab, 'a', 'b', 'bottom')).toEqual([{ axis: 'column', children: ['a', 'b'], ratios: [0.5, 0.5] }]);
    });

    it('dissolves a pair whose member is pulled elsewhere', () => {
        const ab = insertPane([], 'a', 'b', 'right');
        const next = insertPane(ab, 'x', 'b', 'right');
        expect(treeOf(next, 'a')).toBeNull();
        expect(next).toHaveLength(1);
    });

    it('is a no-op for self drops and for a thread already where it would land', () => {
        const ab = insertPane([], 'a', 'b', 'right');
        expect(insertPane(ab, 'a', 'a', 'right')).toBe(ab);
        expect(insertPane(ab, 'a', 'b', 'right')).toBe(ab);
        expect(insertPane(ab, 'b', 'a', 'left')).toBe(ab);
    });

    it('removes a pane, collapsing a container left with one child into its parent', () => {
        const ab = insertPane([], 'a', 'b', 'right');
        expect(removePane(ab, 'a')).toEqual([]);
        const three = setBranchRatios(insertPane(ab, 'b', 'c', 'right'), 'a', [], [0.5, 0.25, 0.25]);
        expect(removePane(three, 'a')).toEqual([{ axis: 'row', children: ['b', 'c'], ratios: [0.5, 0.5] }]);
        // row[a, column[b, c]] minus c: b takes the column's slot.
        const nested = insertPane(ab, 'b', 'c', 'bottom');
        expect(removePane(nested, 'c')).toEqual([{ axis: 'row', children: ['a', 'b'], ratios: [0.5, 0.5] }]);
        // ... minus a: the column becomes the tree.
        expect(removePane(nested, 'a')).toEqual([{ axis: 'column', children: ['b', 'c'], ratios: [0.5, 0.5] }]);
        expect(removePane(nested, 'zzz')).toBe(nested);
    });

    it('merges a collapsed grandchild that lines up with its new parent', () => {
        // row[a, column[b, row[c, d]]] minus b → row[a, c, d], c and d sharing the column's slot.
        const tree = insertPane(insertPane(insertPane([], 'a', 'b', 'right'), 'b', 'c', 'bottom'), 'c', 'd', 'right');
        const merged = removePane(tree, 'b')[0];
        expect(merged.children).toEqual(['a', 'c', 'd']);
        expect(merged.ratios).toEqual([0.5, 0.25, 0.25]);
    });

    it('finds a pane’s container and a branch by path', () => {
        const tree = insertPane(insertPane([], 'a', 'b', 'right'), 'b', 'c', 'bottom')[0];
        expect(containerOf(tree, 'a')).toMatchObject({ path: [], index: 0 });
        expect(containerOf(tree, 'c')).toMatchObject({ path: [1], index: 1, branch: { axis: 'column' } });
        expect(containerOf(tree, 'zzz')).toBeNull();
        expect(branchAt(tree, [1])?.axis).toBe('column');
        expect(branchAt(tree, [0])).toBeNull();
        expect(branchAt(tree, [1, 0])).toBeNull();
        expect(leavesOf(tree)).toEqual(['a', 'b', 'c']);
    });

    it('remembers dividers for one branch and leaves the rest alone', () => {
        const tree = insertPane(insertPane([], 'a', 'b', 'right'), 'b', 'c', 'bottom');
        const next = setBranchRatios(tree, 'c', [1], [0.3, 0.7]);
        expect(branchAt(next[0], [1])?.ratios).toEqual([0.3, 0.7]);
        expect(next[0].ratios).toEqual([0.5, 0.5]);
        expect(setBranchRatios(next, 'c', [1], [0.3, 0.7])).toBe(next);
        expect(setBranchRatios(next, 'c', [1], [0.3, 0.3, 0.4])).toBe(next);
        expect(setBranchRatios(next, 'zzz', [], [0.3, 0.7])).toBe(next);
    });

    it('parses stored trees strictly', () => {
        const good = [{ axis: 'row', children: ['a', { axis: 'column', children: ['b', 'c'] }], ratios: [0.5, 0.5] }];
        expect(parseChatSplitTrees(JSON.stringify(good))).toEqual(good);
        expect(parseChatSplitTrees('nope')).toEqual([]);
        expect(parseChatSplitTrees(JSON.stringify([{ axis: 'row', children: ['a'] }]))).toEqual([]);
        expect(parseChatSplitTrees(JSON.stringify([{ axis: 'row', children: ['a', { axis: 'row', children: ['b', 'c'] }] }]))).toEqual([]);
        expect(parseChatSplitTrees(JSON.stringify([{ axis: 'row', children: ['a', 'a'] }]))).toEqual([]);
        expect(parseChatSplitTrees(JSON.stringify([{ axis: 'row', children: ['a', 'b'], ratios: [1] }]))).toEqual([]);
        const twice = [
            { axis: 'row', children: ['a', 'b'] },
            { axis: 'column', children: ['b', 'c'] },
        ];
        expect(parseChatSplitTrees(JSON.stringify(twice))).toEqual([twice[0]]);
    });

    it('converts the flat groups and the pair map that came before', () => {
        expect(treesFromFlatGroups(JSON.stringify([{ axis: 'row', panes: ['a', 'b', 'c'], ratios: [0.3, 0.4, 0.3] }, { bad: true }]))).toEqual([
            { axis: 'row', children: ['a', 'b', 'c'], ratios: [0.3, 0.4, 0.3] },
        ]);
        expect(treesFromLegacyPairs(JSON.stringify({ a: { partnerId: 'b', side: 'left', ratio: 0.6 }, c: { partnerId: 'd', side: 'bottom' } }))).toEqual([
            { axis: 'row', children: ['b', 'a'], ratios: [0.4, 0.6] },
            { axis: 'column', children: ['c', 'd'] },
        ]);
    });

    it('persists through the store, converting older layouts once', () => {
        const backing = new Map<string, string>();
        const storage = {
            getItem: (key: string) => backing.get(key) ?? null,
            setItem: (key: string, value: string) => void backing.set(key, value),
            removeItem: (key: string) => void backing.delete(key),
        } as unknown as Storage;
        backing.set('alma:chat-split-groups', JSON.stringify([{ axis: 'row', panes: ['a', 'b'] }]));
        const store = createChatSplitTreeStore(storage);
        expect(store.get()).toEqual([{ axis: 'row', children: ['a', 'b'] }]);
        expect(backing.has('alma:chat-split-groups')).toBe(false);
        let notified = 0;
        store.subscribe(() => notified++);
        store.set(insertPane(store.get(), 'b', 'c', 'bottom'));
        expect(notified).toBe(1);
        expect(JSON.parse(backing.get(CHAT_SPLIT_TREES_STORAGE_KEY) ?? '[]')[0].children[1].axis).toBe('column');
        store.set([]);
        expect(backing.has(CHAT_SPLIT_TREES_STORAGE_KEY)).toBe(false);
    });
});
