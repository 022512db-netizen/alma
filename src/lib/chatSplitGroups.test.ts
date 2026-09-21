import { describe, expect, it } from 'vitest';
import {
    CHAT_SPLIT_GROUPS_STORAGE_KEY,
    createChatSplitGroupStore,
    groupOf,
    groupsFromLegacyPairs,
    insertPane,
    parseChatSplitGroups,
    removePane,
    setGroupRatios,
} from './chatSplitGroups';

describe('chatSplitGroups', () => {
    it('opens a group of two on the dropped side', () => {
        expect(insertPane([], 'a', 'b', 'right')).toEqual([{ axis: 'row', panes: ['a', 'b'], ratios: [0.5, 0.5] }]);
        expect(insertPane([], 'a', 'b', 'left')).toEqual([{ axis: 'row', panes: ['b', 'a'], ratios: [0.5, 0.5] }]);
        expect(insertPane([], 'a', 'b', 'bottom')[0]).toMatchObject({ axis: 'column', panes: ['a', 'b'] });
    });

    it('inserts a third pane next to the one it was dropped on instead of replacing anything', () => {
        const two = insertPane([], 'a', 'b', 'right');
        expect(insertPane(two, 'a', 'c', 'right')[0].panes).toEqual(['a', 'c', 'b']);
        expect(insertPane(two, 'a', 'c', 'left')[0].panes).toEqual(['c', 'a', 'b']);
        expect(insertPane(two, 'b', 'c', 'right')[0].panes).toEqual(['a', 'b', 'c']);
        expect(insertPane(two, 'b', 'c', 'bottom')[0].panes).toEqual(['a', 'b', 'c']);
    });

    it('gives the newcomer an equal share and scales the rest', () => {
        const two = setGroupRatios(insertPane([], 'a', 'b', 'right'), 'a', [0.75, 0.25]);
        const three = insertPane(two, 'b', 'c', 'right')[0];
        expect(three.ratios?.[0]).toBeCloseTo(0.5);
        expect(three.ratios?.[1]).toBeCloseTo(1 / 6);
        expect(three.ratios?.[2]).toBeCloseTo(1 / 3);
    });

    it('moves a thread that is already grouped, across and within groups', () => {
        const ab = insertPane([], 'a', 'b', 'right');
        const abcd = insertPane(insertPane(ab, 'b', 'c', 'right'), 'c', 'd', 'right');
        expect(insertPane(abcd, 'a', 'd', 'left')[0].panes).toEqual(['d', 'a', 'b', 'c']);
        const other = insertPane(abcd, 'x', 'b', 'right');
        expect(groupOf(other, 'a')?.panes).toEqual(['a', 'c', 'd']);
        expect(groupOf(other, 'b')?.panes).toEqual(['x', 'b']);
    });

    it('dissolves a group of two whose member is pulled elsewhere', () => {
        const ab = insertPane([], 'a', 'b', 'right');
        const next = insertPane(ab, 'x', 'b', 'right');
        expect(groupOf(next, 'a')).toBeNull();
        expect(next).toHaveLength(1);
    });

    it('is a no-op for self drops and for a thread already where it would land', () => {
        const ab = insertPane([], 'a', 'b', 'right');
        expect(insertPane(ab, 'a', 'a', 'right')).toBe(ab);
        expect(insertPane(ab, 'a', 'b', 'right')).toBe(ab);
        expect(insertPane(ab, 'b', 'a', 'left')).toBe(ab);
    });

    it('removes a pane, dissolving a pair and renormalizing a larger group', () => {
        const ab = insertPane([], 'a', 'b', 'right');
        expect(removePane(ab, 'a')).toEqual([]);
        expect(removePane(ab, 'zzz')).toBe(ab);
        const abc = setGroupRatios(insertPane(ab, 'b', 'c', 'right'), 'a', [0.5, 0.25, 0.25]);
        const ac = removePane(abc, 'b')[0];
        expect(ac.panes).toEqual(['a', 'c']);
        expect(ac.ratios?.[0]).toBeCloseTo(2 / 3);
        expect(ac.ratios?.[1]).toBeCloseTo(1 / 3);
    });

    it('remembers dividers for the whole group and ignores mismatched lists', () => {
        const ab = insertPane([], 'a', 'b', 'right');
        const set = setGroupRatios(ab, 'b', [0.3, 0.7]);
        expect(set[0].ratios).toEqual([0.3, 0.7]);
        expect(setGroupRatios(set, 'b', [0.3, 0.7])).toBe(set);
        expect(setGroupRatios(set, 'a', [0.3, 0.3, 0.4])).toBe(set);
    });

    it('parses stored lists defensively', () => {
        expect(parseChatSplitGroups(null)).toEqual([]);
        expect(parseChatSplitGroups('nope')).toEqual([]);
        expect(parseChatSplitGroups('{}')).toEqual([]);
        const raw = JSON.stringify([
            { axis: 'row', panes: ['a', 'b', 'c'] },
            { axis: 'row', panes: ['a', 'd'] },
            { axis: 'column', panes: ['e'] },
            { axis: 'diagonal', panes: ['f', 'g'] },
            { axis: 'column', panes: ['h', 'i'], ratios: [0.4, 0.6] },
            { axis: 'column', panes: ['j', 'k'], ratios: [0.4] },
        ]);
        expect(parseChatSplitGroups(raw)).toEqual([
            { axis: 'row', panes: ['a', 'b', 'c'] },
            { axis: 'column', panes: ['h', 'i'], ratios: [0.4, 0.6] },
        ]);
    });

    it('converts the old one-partner pairing map', () => {
        const raw = JSON.stringify({
            a: { partnerId: 'b', side: 'right', ratio: 0.6 },
            b: { partnerId: 'a', side: 'left', ratio: 0.4 },
            c: { partnerId: 'd', side: 'bottom' },
            d: { partnerId: 'c', side: 'top' },
            e: { partnerId: 'e', side: 'left' },
        });
        expect(groupsFromLegacyPairs(raw)).toEqual([
            { axis: 'row', panes: ['a', 'b'], ratios: [0.6, 0.4] },
            { axis: 'column', panes: ['c', 'd'] },
        ]);
    });

    it('persists through the store and notifies subscribers', () => {
        const backing = new Map<string, string>();
        const storage = {
            getItem: (k: string) => backing.get(k) ?? null,
            setItem: (k: string, v: string) => void backing.set(k, v),
            removeItem: (k: string) => void backing.delete(k),
        } as unknown as Storage;
        backing.set('alma:chat-split-pairs', JSON.stringify({ a: { partnerId: 'b', side: 'right' }, b: { partnerId: 'a', side: 'left' } }));
        const store = createChatSplitGroupStore(storage);
        expect(store.get()).toEqual([{ axis: 'row', panes: ['a', 'b'] }]);
        expect(backing.has('alma:chat-split-pairs')).toBe(false);
        let notified = 0;
        store.subscribe(() => {
            notified += 1;
        });
        store.set(insertPane(store.get(), 'b', 'c', 'right'));
        expect(notified).toBe(1);
        expect(JSON.parse(backing.get(CHAT_SPLIT_GROUPS_STORAGE_KEY)!)[0].panes).toEqual(['a', 'b', 'c']);
        store.set([]);
        expect(backing.has(CHAT_SPLIT_GROUPS_STORAGE_KEY)).toBe(false);
        expect(createChatSplitGroupStore(storage).get()).toEqual([]);
    });
});
